package archive

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
	"github.com/AspirinMX/yuki/pkg/pagination"
)

const (
	defaultArchiveTopK = 6
	maxArchiveTopK     = 20
)

// Service orchestrates L3 archive ingestion (dialogue segments, text/code docs, web snapshots,
// and unified image/PDF extraction), Transactional Outbox emission, and ES hybrid search + neighbor expansion.
type Service struct {
	repo      Repository
	index     SearchIndex
	embedder  search.Embedder
	timeline  TimelineReader
	extractor VisualDocumentExtractor
	nowFunc   func() time.Time
}

// NewService constructs the L3 archive Service.
func NewService(
	repo Repository,
	index SearchIndex,
	embedder search.Embedder,
	timeline TimelineReader,
	extractor VisualDocumentExtractor,
) *Service {
	return &Service{
		repo:      repo,
		index:     index,
		embedder:  embedder,
		timeline:  timeline,
		extractor: extractor,
		nowFunc:   time.Now,
	}
}

// IngestTextDocument chunks and stores a text/Markdown/code document, note, or web snapshot idempotently.
func (s *Service) IngestTextDocument(ctx context.Context, in IngestTextInput) (Document, error) {
	body := strings.TrimSpace(in.Content)
	if body == "" {
		return Document{}, domain.ValidationError("document content is required")
	}
	scope, err := normalizeScope(in.Scope)
	if err != nil {
		return Document{}, err
	}
	srcType := normalizeSourceType(in.SourceType)
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = srcType
	}
	checksum := crypto.SHA256Hex([]byte(in.SourceURL + "\n" + body))

	// Deduplicate identical uploads / web snapshots per (user_id, assistant_id, source_type, checksum).
	if existing, found, err := s.repo.FindByChecksum(ctx, in.UserID, in.AssistantID, srcType, checksum); err == nil && found {
		return existing, nil
	}

	textChunks := search.ChunkText(body, search.DefaultChunkTargetTokens, search.DefaultChunkOverlapTokens)
	if len(textChunks) == 0 {
		return Document{}, domain.ValidationError("document yielded no indexable chunks")
	}

	now := s.nowFunc().UTC()
	doc := Document{
		ID:           id.New(),
		UserID:       in.UserID,
		AssistantID:  in.AssistantID,
		Scope:        scope,
		SourceType:   srcType,
		AssetID:      in.AssetID,
		Title:        title,
		SourceURL:    strings.TrimSpace(in.SourceURL),
		Checksum:     checksum,
		ChunkCount:   len(textChunks),
		IngestStatus: IngestStatusReady,
		Metadata:     json.RawMessage(`{}`),
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	chunks := make([]Chunk, 0, len(textChunks))
	events := make([]search.OutboxEvent, 0, len(textChunks))
	for _, tc := range textChunks {
		ch := Chunk{
			ID:          id.New(),
			UserID:      doc.UserID,
			DocID:       doc.ID,
			AssistantID: doc.AssistantID,
			Scope:       doc.Scope,
			ChunkIndex:  tc.Index,
			Content:     tc.Content,
			TokenCount:  tc.TokenCount,
			Metadata:    json.RawMessage(`{}`),
			CreatedAt:   now,
		}
		chunks = append(chunks, ch)
		events = append(events, buildChunkOutboxEvent(doc, ch))
	}

	return s.repo.CreateDocumentWithChunksAndOutbox(ctx, doc, chunks, events)
}

// IngestVisualAsset extracts searchable text from an image or PDF asset stored in RustFS via
// the unified OpenAI Responses API Base64 pipeline and indexes the resulting chunks with asset_id link.
func (s *Service) IngestVisualAsset(ctx context.Context, in IngestVisualInput) (Document, error) {
	if s.extractor == nil {
		return Document{}, domain.ValidationError("visual document extractor is not configured")
	}
	extracted, filename, mimeType, err := s.extractor.ExtractVisualDocument(ctx, in.UserID, in.AssetID)
	if err != nil {
		return Document{}, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = filename
	}
	if title == "" {
		title = fmt.Sprintf("visual-%s", in.AssetID.String()[:8])
	}
	assetID := in.AssetID
	return s.IngestTextDocument(ctx, IngestTextInput{
		UserID:      in.UserID,
		AssistantID: in.AssistantID,
		Scope:       in.Scope,
		SourceType:  SourceVisualDocument,
		AssetID:     &assetID,
		Title:       fmt.Sprintf("%s (%s)", title, mimeType),
		Content:     extracted,
	})
}

// ArchiveTimelineRange deterministically archives unarchived dialogue turns up to upToSeq
// (called post-turn and as a safety hook right before Step 3 80% Compact).
func (s *Service) ArchiveTimelineRange(ctx context.Context, userID, assistantID uuid.UUID, upToSeq int64, minDelta int64) (int, error) {
	if s.timeline == nil || upToSeq <= 0 {
		return 0, nil
	}
	archivedUntil, err := s.repo.GetArchivedUntilSeq(ctx, userID, assistantID)
	if err != nil {
		return 0, err
	}
	if upToSeq <= archivedUntil {
		return 0, nil
	}
	if minDelta > 0 && (upToSeq-archivedUntil) < minDelta {
		return 0, nil
	}

	turns, err := s.timeline.ListTimelineTurns(ctx, userID, assistantID, archivedUntil+1, upToSeq, 500)
	if err != nil {
		return 0, err
	}
	if len(turns) == 0 {
		return 0, nil
	}

	segs := search.ChunkTimelineMessages(turns, search.DefaultChunkTargetTokens)
	if len(segs) == 0 {
		return 0, nil
	}

	now := s.nowFunc().UTC()
	firstSeq := segs[0].SeqStart
	lastSeq := segs[len(segs)-1].SeqEnd
	doc := Document{
		ID:           id.New(),
		UserID:       userID,
		AssistantID:  assistantID,
		Scope:        ScopeAssistant,
		SourceType:   SourceTimelineSegment,
		Title:        fmt.Sprintf("Conversation seq %d..%d", firstSeq, lastSeq),
		SeqStart:     &firstSeq,
		SeqEnd:       &lastSeq,
		Checksum:     fmt.Sprintf("timeline:%s:%d:%d", assistantID.String(), firstSeq, lastSeq),
		ChunkCount:   len(segs),
		IngestStatus: IngestStatusReady,
		Metadata:     json.RawMessage(`{}`),
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	chunks := make([]Chunk, 0, len(segs))
	events := make([]search.OutboxEvent, 0, len(segs))
	for _, seg := range segs {
		segMeta, _ := json.Marshal(map[string]int64{"seq_start": seg.SeqStart, "seq_end": seg.SeqEnd})
		ch := Chunk{
			ID:          id.New(),
			UserID:      userID,
			DocID:       doc.ID,
			AssistantID: assistantID,
			Scope:       ScopeAssistant,
			ChunkIndex:  seg.Index,
			Content:     seg.Content,
			TokenCount:  seg.TokenCount,
			Metadata:    segMeta,
			CreatedAt:   now,
		}
		chunks = append(chunks, ch)
		ev := buildChunkOutboxEvent(doc, ch)
		ss, se := seg.SeqStart, seg.SeqEnd
		ev.SeqStart = &ss
		ev.SeqEnd = &se
		events = append(events, ev)
	}

	if _, err := s.repo.CreateDocumentWithChunksAndOutbox(ctx, doc, chunks, events); err != nil {
		return 0, err
	}
	if err := s.repo.AdvanceArchivedUntilSeq(ctx, userID, assistantID, lastSeq); err != nil {
		return len(chunks), err
	}
	return len(chunks), nil
}

// ListDocuments lists archived documents for an assistant.
func (s *Service) ListDocuments(ctx context.Context, filter ListDocumentsFilter) ([]Document, error) {
	filter.Limit = pagination.ClampLimit(filter.Limit, 50, 200)
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	return s.repo.ListDocuments(ctx, filter)
}

// DeleteDocument cascades chunk deletion in PostgreSQL and emits an archive.doc_delete outbox event.
func (s *Service) DeleteDocument(ctx context.Context, userID, assistantID, docID uuid.UUID) error {
	now := s.nowFunc().UTC()
	dID := docID
	delEvt := search.OutboxEvent{
		EventID:     id.New(),
		EventType:   search.EventArchiveDocDelete,
		ID:          docID,
		DocID:       &dID,
		UserID:      userID,
		AssistantID: assistantID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	return s.repo.DeleteDocumentWithOutbox(ctx, userID, assistantID, docID, delEvt)
}

// Search executes hybrid BM25 + 512d kNN search via Elasticsearch routed by user_id,
// normalizes both keyword and vector scores onto [0, 1] before weighted fusion,
// hydrates chunks from PostgreSQL, and optionally stitches neighbor chunks (chunk_index - 1..+1).
func (s *Service) Search(ctx context.Context, in SearchInput) ([]SearchHit, error) {
	q := strings.TrimSpace(in.Query)
	if q == "" {
		return nil, domain.ValidationError("query is required")
	}
	topK := pagination.ClampLimit(in.TopK, defaultArchiveTopK, maxArchiveTopK)

	if s.index == nil {
		chunks, docs, err := s.repo.FallbackSearch(ctx, SearchInput{
			UserID:      in.UserID,
			AssistantID: in.AssistantID,
			Query:       q,
			SourceType:  in.SourceType,
			DocID:       in.DocID,
			Scope:       in.Scope,
			TopK:        topK,
		})
		if err != nil {
			return nil, err
		}
		hits := make([]SearchHit, 0, len(chunks))
		for i, ch := range chunks {
			if ch.UserID != in.UserID {
				continue
			}
			hits = append(hits, enrichHit(ch, docs[ch.DocID], 1.0/float64(i+1), 0, 0))
		}
		if in.ExpandNeighbors {
			s.attachNeighbors(ctx, in.UserID, hits)
		}
		return hits, nil
	}

	var qVec []float32
	if s.embedder != nil {
		if vec, err := s.embedder.EmbedQuery(ctx, q); err == nil {
			qVec = vec
		}
	}

	bm25Hits, vecHits, err := s.index.SearchArchive(ctx, SearchQuery{
		UserID:         in.UserID,
		AssistantID:    in.AssistantID,
		QueryText:      q,
		QueryVector:    qVec,
		SourceType:     in.SourceType,
		DocID:          in.DocID,
		Scope:          in.Scope,
		CandidateLimit: max(40, topK*4),
	})
	if err != nil {
		return nil, err
	}

	fused := search.FuseNormalized(bm25Hits, vecHits, search.DefaultBM25Weight, search.DefaultVectorWeight)
	if len(fused) == 0 {
		return nil, nil
	}
	if len(fused) > topK {
		fused = fused[:topK]
	}

	ids := make([]uuid.UUID, 0, len(fused))
	for _, f := range fused {
		ids = append(ids, f.ID)
	}
	chunks, docs, err := s.repo.GetChunksByIDs(ctx, in.UserID, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]Chunk, len(chunks))
	for _, ch := range chunks {
		if ch.UserID != in.UserID {
			continue
		}
		if ch.Scope == ScopeAssistant && ch.AssistantID != in.AssistantID {
			continue
		}
		byID[ch.ID] = ch
	}

	out := make([]SearchHit, 0, len(fused))
	for _, f := range fused {
		ch, ok := byID[f.ID]
		if !ok {
			continue
		}
		out = append(out, enrichHit(ch, docs[ch.DocID], f.Score, f.BM25Score, f.VectorScore))
	}

	if in.ExpandNeighbors && len(out) > 0 {
		s.attachNeighbors(ctx, in.UserID, out)
	}
	return out, nil
}

func (s *Service) attachNeighbors(ctx context.Context, userID uuid.UUID, hits []SearchHit) {
	seen := make(map[DocChunkIndex]struct{}, len(hits)*3)
	pairs := make([]DocChunkIndex, 0, len(hits)*3)
	for _, h := range hits {
		for delta := -1; delta <= 1; delta++ {
			idx := h.Chunk.ChunkIndex + delta
			if idx < 0 {
				continue
			}
			p := DocChunkIndex{DocID: h.Chunk.DocID, ChunkIndex: idx}
			if _, ok := seen[p]; !ok {
				seen[p] = struct{}{}
				pairs = append(pairs, p)
			}
		}
	}
	neighbors, err := s.repo.GetNeighborChunks(ctx, userID, pairs)
	if err != nil || len(neighbors) == 0 {
		return
	}
	byDoc := make(map[uuid.UUID][]Chunk)
	for _, n := range neighbors {
		if n.UserID == userID {
			byDoc[n.DocID] = append(byDoc[n.DocID], n)
		}
	}
	for i := range hits {
		docChunks := byDoc[hits[i].Chunk.DocID]
		var window []Chunk
		for _, nc := range docChunks {
			if nc.ChunkIndex >= hits[i].Chunk.ChunkIndex-1 && nc.ChunkIndex <= hits[i].Chunk.ChunkIndex+1 {
				window = append(window, nc)
			}
		}
		sort.Slice(window, func(a, b int) bool { return window[a].ChunkIndex < window[b].ChunkIndex })
		parts := make([]string, 0, len(window))
		for _, w := range window {
			parts = append(parts, w.Content)
		}
		if len(parts) > 0 {
			hits[i].Expanded = strings.Join(parts, "\n---\n")
		}
	}
}

func enrichHit(ch Chunk, doc Document, score, bm25, vec float64) SearchHit {
	hit := SearchHit{
		Chunk:       ch,
		DocTitle:    doc.Title,
		SourceType:  doc.SourceType,
		SourceURL:   doc.SourceURL,
		AssetID:     doc.AssetID,
		SeqStart:    doc.SeqStart,
		SeqEnd:      doc.SeqEnd,
		Score:       score,
		BM25Score:   bm25,
		VectorScore: vec,
	}
	if len(ch.Metadata) > 0 {
		var meta struct {
			SeqStart *int64 `json:"seq_start"`
			SeqEnd   *int64 `json:"seq_end"`
		}
		if json.Unmarshal(ch.Metadata, &meta) == nil {
			if meta.SeqStart != nil {
				hit.SeqStart = meta.SeqStart
			}
			if meta.SeqEnd != nil {
				hit.SeqEnd = meta.SeqEnd
			}
		}
	}
	return hit
}

func normalizeScope(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ScopeAssistant, nil
	}
	if s != ScopeAssistant && s != ScopeUserVault {
		return "", domain.ValidationError("invalid archive scope %q", s)
	}
	return s, nil
}

func normalizeSourceType(raw string) string {
	switch strings.TrimSpace(raw) {
	case SourceTimelineSegment, SourceUploadedFile, SourceVisualDocument, SourceWebSnapshot, SourceNote:
		return strings.TrimSpace(raw)
	default:
		return SourceNote
	}
}

func buildChunkOutboxEvent(doc Document, ch Chunk) search.OutboxEvent {
	dID := doc.ID
	return search.OutboxEvent{
		EventID:     id.New(),
		EventType:   search.EventArchiveChunkUpsert,
		ID:          ch.ID,
		DocID:       &dID,
		UserID:      ch.UserID,
		AssistantID: ch.AssistantID,
		Scope:       ch.Scope,
		SourceType:  doc.SourceType,
		AssetID:     doc.AssetID,
		Title:       doc.Title,
		SourceURL:   doc.SourceURL,
		ChunkIndex:  ch.ChunkIndex,
		SeqStart:    doc.SeqStart,
		SeqEnd:      doc.SeqEnd,
		Content:     ch.Content,
		TokenCount:  ch.TokenCount,
		IsActive:    true,
		CreatedAt:   ch.CreatedAt,
		UpdatedAt:   ch.CreatedAt,
	}
}
