package episodic

import (
	"context"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/id"
	"github.com/AspirinMX/yuki/pkg/pagination"
)

const (
	maxTagsPerMemory = 12
	defaultTopK      = 8
	maxTopK          = 30
)

// Service manages streamlined L2 episodic memories with bitemporal evolution (supersede/invalidate),
// free converging tags, strict per-user isolation, and hybrid Elasticsearch + RRF retrieval.
type Service struct {
	repo     Repository
	index    SearchIndex
	embedder search.Embedder
	nowFunc  func() time.Time
}

// NewService constructs the L2 episodic memory Service.
func NewService(repo Repository, index SearchIndex, embedder search.Embedder) *Service {
	return &Service{
		repo:     repo,
		index:    index,
		embedder: embedder,
		nowFunc:  time.Now,
	}
}

// Record persists a new L2 episodic memory (or atomically supersedes an older conflicting memory)
// and writes the matching Transactional Outbox events for Debezium -> Kafka -> Elasticsearch sync.
func (s *Service) Record(ctx context.Context, in RecordInput) (Memory, error) {
	content := strings.TrimSpace(in.Content)
	if content == "" {
		return Memory{}, domain.ValidationError("content is required")
	}
	scope, err := normalizeScope(in.Scope)
	if err != nil {
		return Memory{}, err
	}
	now := s.nowFunc().UTC()
	mem := Memory{
		ID:             id.New(),
		UserID:         in.UserID,
		AssistantID:    in.AssistantID,
		Scope:          scope,
		Content:        content,
		Tags:           NormalizeTags(in.Tags),
		EventAt:        in.EventAt,
		ValidFrom:      now,
		SourceRunID:    in.SourceRunID,
		SourceSeqStart: in.SourceSeqStart,
		SourceSeqEnd:   in.SourceSeqEnd,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	upsertEvt := buildUpsertEvent(mem)
	if in.SupersedesID != nil && *in.SupersedesID != uuid.Nil {
		newID := mem.ID
		patchEvt := search.OutboxEvent{
			EventID:      id.New(),
			EventType:    search.EventEpisodicPatchState,
			ID:           *in.SupersedesID,
			UserID:       mem.UserID,
			AssistantID:  mem.AssistantID,
			IsActive:     false,
			ValidTo:      &now,
			SupersededBy: &newID,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		return s.repo.SupersedeWithOutbox(ctx, *in.SupersedesID, mem, patchEvt, upsertEvt)
	}
	return s.repo.CreateWithOutbox(ctx, mem, upsertEvt)
}

// Update edits an existing memory's content/tags or marks it invalidated (without re-embedding on invalidate).
func (s *Service) Update(ctx context.Context, in UpdateInput) (Memory, error) {
	now := s.nowFunc().UTC()
	if in.Invalidate {
		patchEvt := search.OutboxEvent{
			EventID:     id.New(),
			EventType:   search.EventEpisodicPatchState,
			ID:          in.MemoryID,
			UserID:      in.UserID,
			AssistantID: in.AssistantID,
			IsActive:    false,
			ValidTo:     &now,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		return s.repo.InvalidateWithOutbox(ctx, in.UserID, in.AssistantID, in.MemoryID, now, patchEvt)
	}

	var cleanContent *string
	if in.Content != nil {
		c := strings.TrimSpace(*in.Content)
		if c == "" {
			return Memory{}, domain.ValidationError("content cannot be empty")
		}
		cleanContent = &c
	}
	var cleanTags []string
	if in.HasTags {
		cleanTags = NormalizeTags(in.Tags)
	}
	if cleanContent == nil && !in.HasTags {
		return Memory{}, domain.ValidationError("nothing to update")
	}

	// Repository fills exact persisted fields into the outbox event inside the transaction if needed;
	// pass template event carrying ID, UserID, AssistantID, and updated values.
	placeholder := search.OutboxEvent{
		EventID:     id.New(),
		EventType:   search.EventEpisodicUpsert,
		ID:          in.MemoryID,
		UserID:      in.UserID,
		AssistantID: in.AssistantID,
		IsActive:    true,
		UpdatedAt:   now,
	}
	return s.repo.UpdateWithOutbox(ctx, in.UserID, in.AssistantID, in.MemoryID, cleanContent, cleanTags, in.HasTags, now, placeholder)
}

// Delete removes an L2 memory and emits a delete outbox event for Elasticsearch.
func (s *Service) Delete(ctx context.Context, userID, assistantID, memoryID uuid.UUID) error {
	now := s.nowFunc().UTC()
	delEvt := search.OutboxEvent{
		EventID:     id.New(),
		EventType:   search.EventEpisodicDelete,
		ID:          memoryID,
		UserID:      userID,
		AssistantID: assistantID,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	return s.repo.DeleteWithOutbox(ctx, userID, assistantID, memoryID, delEvt)
}

// List browses L2 memories for UI inspection (optionally filtered by an existing tag).
func (s *Service) List(ctx context.Context, filter ListFilter) ([]Memory, error) {
	filter.Limit = pagination.ClampLimit(filter.Limit, 50, 200)
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	if filter.Tag != "" {
		norm := NormalizeTags([]string{filter.Tag})
		if len(norm) > 0 {
			filter.Tag = norm[0]
		}
	}
	return s.repo.List(ctx, filter)
}

// ListTopTags returns the most frequently used tags for an assistant so the Curator reuses them.
func (s *Service) ListTopTags(ctx context.Context, userID, assistantID uuid.UUID, limit int) ([]TagCount, error) {
	limit = pagination.ClampLimit(limit, 30, 100)
	return s.repo.ListTopTags(ctx, userID, assistantID, limit)
}

// Search executes hybrid BM25 + 512d kNN search via Elasticsearch routed by user_id,
// normalizes both keyword and vector scores onto [0, 1] before weighted fusion,
// and hydrates authoritative records from PostgreSQL with strict cross-user isolation checks.
func (s *Service) Search(ctx context.Context, in SearchInput) ([]SearchHit, error) {
	q := strings.TrimSpace(in.Query)
	if q == "" {
		return nil, domain.ValidationError("query is required")
	}
	if in.Scope != "" && in.Scope != ScopeAssistant && in.Scope != ScopeGlobalPersonal {
		return nil, domain.ValidationError("invalid scope %q", in.Scope)
	}
	topK := pagination.ClampLimit(in.TopK, defaultTopK, maxTopK)

	if s.index == nil {
		// Graceful fallback when ES is not wired in minimal unit tests.
		rows, err := s.repo.FallbackSearch(ctx, SearchInput{
			UserID:            in.UserID,
			AssistantID:       in.AssistantID,
			Query:             q,
			Scope:             in.Scope,
			IncludeHistorical: in.IncludeHistorical,
			TimeFrom:          in.TimeFrom,
			TimeTo:            in.TimeTo,
			TopK:              topK,
		})
		if err != nil {
			return nil, err
		}
		hits := make([]SearchHit, 0, len(rows))
		for i, m := range rows {
			if m.UserID != in.UserID {
				continue
			}
			hits = append(hits, SearchHit{
				Memory: m,
				Score:  1.0 / float64(i+1),
			})
		}
		return hits, nil
	}

	var qVec []float32
	if s.embedder != nil {
		if vec, err := s.embedder.EmbedQuery(ctx, q); err == nil {
			qVec = vec
		}
	}

	bm25Hits, vecHits, err := s.index.SearchEpisodic(ctx, SearchQuery{
		UserID:            in.UserID,
		AssistantID:       in.AssistantID,
		QueryText:         q,
		QueryVector:       qVec,
		Scope:             in.Scope,
		IncludeHistorical: in.IncludeHistorical,
		TimeFrom:          in.TimeFrom,
		TimeTo:            in.TimeTo,
		CandidateLimit:    max(40, topK*4),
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
	rows, err := s.repo.GetByIDs(ctx, in.UserID, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]Memory, len(rows))
	for _, m := range rows {
		// Defense-in-depth multi-tenant isolation: never return another user's memory even if index leaked.
		if m.UserID != in.UserID {
			continue
		}
		if !in.IncludeHistorical && !m.IsActive() {
			continue
		}
		if m.Scope == ScopeAssistant && m.AssistantID != in.AssistantID {
			continue
		}
		byID[m.ID] = m
	}

	out := make([]SearchHit, 0, len(fused))
	for _, f := range fused {
		mem, ok := byID[f.ID]
		if !ok {
			continue
		}
		out = append(out, SearchHit{
			Memory:      mem,
			Score:       f.Score,
			BM25Score:   f.BM25Score,
			VectorScore: f.VectorScore,
		})
	}
	return out, nil
}

// NormalizeTags trims, lowercases ASCII characters, deduplicates, and caps tag count.
func NormalizeTags(raw []string) []string {
	if len(raw) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, min(len(raw), maxTagsPerMemory))
	for _, t := range raw {
		clean := strings.TrimSpace(t)
		if clean == "" {
			continue
		}
		clean = lowercaseASCII(clean)
		if len([]rune(clean)) > 32 {
			clean = string([]rune(clean)[:32])
		}
		if _, dup := seen[clean]; dup {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
		if len(out) >= maxTagsPerMemory {
			break
		}
	}
	return out
}

func lowercaseASCII(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r <= unicode.MaxASCII {
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func normalizeScope(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ScopeAssistant, nil
	}
	if s != ScopeAssistant && s != ScopeGlobalPersonal {
		return "", domain.ValidationError("invalid episodic scope %q (must be assistant or global_personal)", s)
	}
	return s, nil
}

func buildUpsertEvent(m Memory) search.OutboxEvent {
	vf := m.ValidFrom
	return search.OutboxEvent{
		EventID:      id.New(),
		EventType:    search.EventEpisodicUpsert,
		ID:           m.ID,
		UserID:       m.UserID,
		AssistantID:  m.AssistantID,
		Scope:        m.Scope,
		Content:      m.Content,
		Tags:         m.Tags,
		IsActive:     m.IsActive(),
		EventAt:      m.EventAt,
		ValidFrom:    &vf,
		ValidTo:      m.ValidTo,
		SupersededBy: m.SupersededBy,
		SeqStart:     m.SourceSeqStart,
		SeqEnd:       m.SourceSeqEnd,
		CreatedAt:    m.CreatedAt,
		UpdatedAt:    m.UpdatedAt,
	}
}
