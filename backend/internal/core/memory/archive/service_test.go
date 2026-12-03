package archive_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/id"
)

type memArchiveRepo struct {
	docs          map[uuid.UUID]archive.Document
	chunks        map[uuid.UUID]archive.Chunk
	outbox        []search.OutboxEvent
	archivedUntil map[uuid.UUID]int64
}

func newMemArchiveRepo() *memArchiveRepo {
	return &memArchiveRepo{
		docs:          make(map[uuid.UUID]archive.Document),
		chunks:        make(map[uuid.UUID]archive.Chunk),
		archivedUntil: make(map[uuid.UUID]int64),
	}
}

func (r *memArchiveRepo) FindByChecksum(_ context.Context, userID, assistantID uuid.UUID, sourceType, checksum string) (archive.Document, bool, error) {
	for _, d := range r.docs {
		if d.UserID == userID && d.AssistantID == assistantID && d.SourceType == sourceType && d.Checksum == checksum {
			return d, true, nil
		}
	}
	return archive.Document{}, false, nil
}

func (r *memArchiveRepo) CreateDocumentWithChunksAndOutbox(_ context.Context, doc archive.Document, chunks []archive.Chunk, events []search.OutboxEvent) (archive.Document, error) {
	r.docs[doc.ID] = doc
	for _, c := range chunks {
		r.chunks[c.ID] = c
	}
	r.outbox = append(r.outbox, events...)
	return doc, nil
}

func (r *memArchiveRepo) GetDocument(_ context.Context, userID, docID uuid.UUID) (archive.Document, error) {
	d, ok := r.docs[docID]
	if !ok || d.UserID != userID {
		return archive.Document{}, domain.ErrNotFound
	}
	return d, nil
}

func (r *memArchiveRepo) ListDocuments(_ context.Context, f archive.ListDocumentsFilter) ([]archive.Document, error) {
	var out []archive.Document
	for _, d := range r.docs {
		if d.UserID == f.UserID && d.AssistantID == f.AssistantID {
			out = append(out, d)
		}
	}
	return out, nil
}

func (r *memArchiveRepo) DeleteDocumentWithOutbox(_ context.Context, userID, _, docID uuid.UUID, ev search.OutboxEvent) error {
	delete(r.docs, docID)
	for cid, ch := range r.chunks {
		if ch.DocID == docID {
			delete(r.chunks, cid)
		}
	}
	r.outbox = append(r.outbox, ev)
	return nil
}

func (r *memArchiveRepo) GetChunksByIDs(_ context.Context, userID uuid.UUID, ids []uuid.UUID) ([]archive.Chunk, map[uuid.UUID]archive.Document, error) {
	var out []archive.Chunk
	docs := make(map[uuid.UUID]archive.Document)
	for _, cid := range ids {
		if ch, ok := r.chunks[cid]; ok && ch.UserID == userID {
			out = append(out, ch)
			docs[ch.DocID] = r.docs[ch.DocID]
		}
	}
	return out, docs, nil
}

func (r *memArchiveRepo) GetNeighborChunks(_ context.Context, userID uuid.UUID, pairs []archive.DocChunkIndex) ([]archive.Chunk, error) {
	want := make(map[archive.DocChunkIndex]struct{}, len(pairs))
	for _, p := range pairs {
		want[p] = struct{}{}
	}
	var out []archive.Chunk
	for _, ch := range r.chunks {
		if ch.UserID != userID {
			continue
		}
		if _, ok := want[archive.DocChunkIndex{DocID: ch.DocID, ChunkIndex: ch.ChunkIndex}]; ok {
			out = append(out, ch)
		}
	}
	return out, nil
}

func (r *memArchiveRepo) GetArchivedUntilSeq(_ context.Context, _, aid uuid.UUID) (int64, error) {
	return r.archivedUntil[aid], nil
}

func (r *memArchiveRepo) AdvanceArchivedUntilSeq(_ context.Context, _, aid uuid.UUID, seq int64) error {
	if seq > r.archivedUntil[aid] {
		r.archivedUntil[aid] = seq
	}
	return nil
}

func (r *memArchiveRepo) FallbackSearch(_ context.Context, in archive.SearchInput) ([]archive.Chunk, map[uuid.UUID]archive.Document, error) {
	var out []archive.Chunk
	docs := make(map[uuid.UUID]archive.Document)
	for _, ch := range r.chunks {
		if ch.UserID == in.UserID {
			out = append(out, ch)
			docs[ch.DocID] = r.docs[ch.DocID]
		}
	}
	return out, docs, nil
}

type fakeTimeline struct {
	turns []search.TimelineTurn
}

func (f *fakeTimeline) ListTimelineTurns(_ context.Context, _, _ uuid.UUID, fromSeq, toSeq int64, _ int) ([]search.TimelineTurn, error) {
	var out []search.TimelineTurn
	for _, t := range f.turns {
		if t.Seq >= fromSeq && t.Seq <= toSeq {
			out = append(out, t)
		}
	}
	return out, nil
}

type fakeHydrator struct {
	mime     string
	filename string
	dataURI  string
}

func (f *fakeHydrator) HydrateBase64DataURI(_ context.Context, _, _ uuid.UUID) (string, string, string, error) {
	return f.mime, f.filename, f.dataURI, nil
}

type fakeVisualCaller struct {
	text string
}

func (f *fakeVisualCaller) ExtractFromDataURI(_ context.Context, _ uuid.UUID, _ string, _ domain.ReasoningEffort, _, _, dataURI, _ string) (string, error) {
	if !strings.HasPrefix(dataURI, "data:") {
		return "", domain.ValidationError("not base64")
	}
	return f.text, nil
}

type fakeArchiveIndex struct {
	bm25 []search.RankedHit
	vec  []search.RankedHit
}

func (f *fakeArchiveIndex) SearchArchive(_ context.Context, _ archive.SearchQuery) ([]search.RankedHit, []search.RankedHit, error) {
	return f.bm25, f.vec, nil
}

func TestArchiveUnifiedVisualExtractorSupportsImageAndPDFRejectsAudio(t *testing.T) {
	uid := id.New()
	aid := id.New()
	assetID := id.New()

	// 1. PDF succeeds via unified extractor.
	extPDF := archive.NewUnifiedVisualExtractor(
		&fakeHydrator{mime: "application/pdf", filename: "spec.pdf", dataURI: "data:application/pdf;base64,JVBERi0="},
		&fakeVisualCaller{text: "Error code 4003 means invite exhausted."},
		domain.DefaultModelName,
		domain.ReasoningLow,
	)
	repo := newMemArchiveRepo()
	svc := archive.NewService(repo, nil, nil, nil, extPDF)
	doc, err := svc.IngestVisualAsset(context.Background(), archive.IngestVisualInput{
		UserID:      uid,
		AssistantID: aid,
		AssetID:     assetID,
	})
	require.NoError(t, err)
	require.Equal(t, archive.SourceVisualDocument, doc.SourceType)
	require.Equal(t, &assetID, doc.AssetID)
	require.Equal(t, 1, doc.ChunkCount)

	// 2. Audio/video explicitly rejected (deferred out of Phase 2).
	extAudio := archive.NewUnifiedVisualExtractor(
		&fakeHydrator{mime: "audio/mpeg", filename: "voice.mp3", dataURI: "data:audio/mpeg;base64,SUQz"},
		&fakeVisualCaller{text: "should not run"},
		domain.DefaultModelName,
		domain.ReasoningLow,
	)
	svcAudio := archive.NewService(repo, nil, nil, nil, extAudio)
	_, err = svcAudio.IngestVisualAsset(context.Background(), archive.IngestVisualInput{
		UserID:      uid,
		AssistantID: aid,
		AssetID:     id.New(),
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "only images and PDFs")
}

func TestArchiveTimelineDedupAndNeighborExpansion(t *testing.T) {
	repo := newMemArchiveRepo()
	idx := &fakeArchiveIndex{}
	now := time.Now().UTC()
	turns := []search.TimelineTurn{
		{Seq: 1, Role: "user", Content: strings.Repeat("First segment about Nginx 502 gateway timeout. ", 40), CreatedAt: now},
		{Seq: 2, Role: "assistant", Content: strings.Repeat("Second segment investigating upstream keepalive. ", 40), CreatedAt: now.Add(time.Minute)},
		{Seq: 3, Role: "user", Content: strings.Repeat("Third segment confirming fix with proxy_read_timeout. ", 40), CreatedAt: now.Add(2 * time.Minute)},
	}
	svc := archive.NewService(repo, idx, nil, &fakeTimeline{turns: turns}, nil)
	uid := id.New()
	aid := id.New()

	n, err := svc.ArchiveTimelineRange(context.Background(), uid, aid, 3, 1)
	require.NoError(t, err)
	require.GreaterOrEqual(t, n, 2)
	// Watermark prevents duplicate archival of same seq range.
	n2, err := svc.ArchiveTimelineRange(context.Background(), uid, aid, 3, 1)
	require.NoError(t, err)
	require.Equal(t, 0, n2)

	// Pick middle chunk and verify Neighbor Expansion stitches chunk-1, chunk, chunk+1.
	var mid archive.Chunk
	for _, ch := range repo.chunks {
		if ch.ChunkIndex == 1 {
			mid = ch
			break
		}
	}
	require.NotEqual(t, uuid.Nil, mid.ID)
	idx.bm25 = []search.RankedHit{{ID: mid.ID, Score: 10, Rank: 1}}

	hits, err := svc.Search(context.Background(), archive.SearchInput{
		UserID:          uid,
		AssistantID:     aid,
		Query:           "keepalive",
		ExpandNeighbors: true,
	})
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.InDelta(t, 1.0, hits[0].Score, 1e-9)
	require.InDelta(t, 1.0, hits[0].BM25Score, 1e-9)
	require.InDelta(t, 0.0, hits[0].VectorScore, 1e-9)
	require.Contains(t, hits[0].Expanded, "Nginx 502")
	require.Contains(t, hits[0].Expanded, "keepalive")
}
