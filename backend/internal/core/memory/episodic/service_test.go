package episodic_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/id"
)

type memRepo struct {
	items  map[uuid.UUID]episodic.Memory
	outbox []search.OutboxEvent
}

func newMemRepo() *memRepo {
	return &memRepo{items: make(map[uuid.UUID]episodic.Memory)}
}

func (r *memRepo) CreateWithOutbox(_ context.Context, mem episodic.Memory, ev search.OutboxEvent) (episodic.Memory, error) {
	r.items[mem.ID] = mem
	r.outbox = append(r.outbox, ev)
	return mem, nil
}

func (r *memRepo) SupersedeWithOutbox(_ context.Context, oldID uuid.UUID, newMem episodic.Memory, oldPatch, newUpsert search.OutboxEvent) (episodic.Memory, error) {
	if old, ok := r.items[oldID]; ok {
		old.ValidTo = oldPatch.ValidTo
		old.SupersededBy = oldPatch.SupersededBy
		r.items[oldID] = old
	}
	r.items[newMem.ID] = newMem
	r.outbox = append(r.outbox, oldPatch, newUpsert)
	return newMem, nil
}

func (r *memRepo) UpdateWithOutbox(_ context.Context, userID, assistantID, memoryID uuid.UUID, content *string, tags []string, hasTags bool, updatedAt time.Time, ev search.OutboxEvent) (episodic.Memory, error) {
	m := r.items[memoryID]
	if content != nil {
		m.Content = *content
	}
	if hasTags {
		m.Tags = tags
	}
	m.UpdatedAt = updatedAt
	r.items[memoryID] = m
	ev.Content = m.Content
	ev.Tags = m.Tags
	r.outbox = append(r.outbox, ev)
	return m, nil
}

func (r *memRepo) InvalidateWithOutbox(_ context.Context, _, _, memoryID uuid.UUID, validTo time.Time, ev search.OutboxEvent) (episodic.Memory, error) {
	m := r.items[memoryID]
	m.ValidTo = &validTo
	r.items[memoryID] = m
	r.outbox = append(r.outbox, ev)
	return m, nil
}

func (r *memRepo) DeleteWithOutbox(_ context.Context, _, _, memoryID uuid.UUID, ev search.OutboxEvent) error {
	delete(r.items, memoryID)
	r.outbox = append(r.outbox, ev)
	return nil
}

func (r *memRepo) GetByIDs(_ context.Context, userID uuid.UUID, ids []uuid.UUID) ([]episodic.Memory, error) {
	var out []episodic.Memory
	for _, mid := range ids {
		if m, ok := r.items[mid]; ok && m.UserID == userID {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *memRepo) List(_ context.Context, f episodic.ListFilter) ([]episodic.Memory, error) {
	var out []episodic.Memory
	for _, m := range r.items {
		if m.UserID != f.UserID {
			continue
		}
		if !f.IncludeHistorical && !m.IsActive() {
			continue
		}
		out = append(out, m)
	}
	return out, nil
}

func (r *memRepo) ListTopTags(_ context.Context, userID, assistantID uuid.UUID, limit int) ([]episodic.TagCount, error) {
	counts := make(map[string]int)
	for _, m := range r.items {
		if m.UserID == userID && m.AssistantID == assistantID && m.IsActive() {
			for _, t := range m.Tags {
				counts[t]++
			}
		}
	}
	var out []episodic.TagCount
	for k, v := range counts {
		out = append(out, episodic.TagCount{Tag: k, Count: v})
	}
	return out, nil
}

func (r *memRepo) FallbackSearch(_ context.Context, in episodic.SearchInput) ([]episodic.Memory, error) {
	return r.List(context.Background(), episodic.ListFilter{UserID: in.UserID, AssistantID: in.AssistantID, IncludeHistorical: in.IncludeHistorical})
}

type fakeSearchIndex struct {
	bm25 []search.RankedHit
	vec  []search.RankedHit
}

func (f *fakeSearchIndex) SearchEpisodic(_ context.Context, _ episodic.SearchQuery) ([]search.RankedHit, []search.RankedHit, error) {
	return f.bm25, f.vec, nil
}

func TestEpisodicSupersedeOutboxAndMultiTenantIsolation(t *testing.T) {
	repo := newMemRepo()
	idx := &fakeSearchIndex{}
	svc := episodic.NewService(repo, idx, nil)

	userA := id.New()
	userB := id.New()
	asstA1 := id.New()
	asstA2 := id.New()

	// 1. Record initial preference with messy casing/duplicates in tags -> normalized cleanly.
	oldMem, err := svc.Record(context.Background(), episodic.RecordInput{
		UserID:      userA,
		AssistantID: asstA1,
		Content:     "User prefers Fiber web framework for Go",
		Tags:        []string{"GoLang", " golang ", "偏好", "偏好"},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"golang", "偏好"}, oldMem.Tags)
	require.Len(t, repo.outbox, 1)
	require.Equal(t, search.EventEpisodicUpsert, repo.outbox[0].EventType)

	// 2. Supersede old memory -> old gets patch_state (no re-embed!), new gets upsert.
	newMem, err := svc.Record(context.Background(), episodic.RecordInput{
		UserID:       userA,
		AssistantID:  asstA1,
		Content:      "User switched to Gin web framework for Go",
		Tags:         []string{"golang", "偏好"},
		SupersedesID: &oldMem.ID,
	})
	require.NoError(t, err)
	require.Len(t, repo.outbox, 3)
	require.Equal(t, search.EventEpisodicPatchState, repo.outbox[1].EventType)
	require.False(t, repo.outbox[1].NeedsEmbedding())
	require.Equal(t, search.EventEpisodicUpsert, repo.outbox[2].EventType)
	require.True(t, repo.outbox[2].NeedsEmbedding())

	// 3. Global personal memory for userA & private memory for userB.
	globalA, err := svc.Record(context.Background(), episodic.RecordInput{
		UserID:      userA,
		AssistantID: asstA2,
		Scope:       episodic.ScopeGlobalPersonal,
		Content:     "User lives in UTC+8 timezone",
		Tags:        []string{"个人"},
	})
	require.NoError(t, err)

	secretB, err := svc.Record(context.Background(), episodic.RecordInput{
		UserID:      userB,
		AssistantID: id.New(),
		Scope:       episodic.ScopeGlobalPersonal,
		Content:     "User B confidential info",
	})
	require.NoError(t, err)

	// Simulate ES returning oldMem (superseded), newMem, globalA, and leaked secretB.
	idx.bm25 = []search.RankedHit{
		{ID: secretB.ID, Score: 99, Rank: 1},
		{ID: oldMem.ID, Score: 15, Rank: 2},
		{ID: newMem.ID, Score: 12, Rank: 3},
		{ID: globalA.ID, Score: 8, Rank: 4},
	}
	idx.vec = []search.RankedHit{
		{ID: newMem.ID, Score: 0.92, Rank: 1},
		{ID: globalA.ID, Score: 0.78, Rank: 2},
	}

	// Default search for userA/asstA1 returns ONLY active newMem + userA's globalA;
	// superseded oldMem is excluded and userB's secretB is strictly blocked!
	hits, err := svc.Search(context.Background(), episodic.SearchInput{
		UserID:      userA,
		AssistantID: asstA1,
		Query:       "Go web framework",
	})
	require.NoError(t, err)
	require.Len(t, hits, 2)
	require.Equal(t, newMem.ID, hits[0].Memory.ID)
	require.Equal(t, globalA.ID, hits[1].Memory.ID)
	for _, h := range hits {
		require.Equal(t, userA, h.Memory.UserID)
		require.True(t, h.Memory.IsActive())
		require.GreaterOrEqual(t, h.Score, 0.0)
		require.LessOrEqual(t, h.Score, 1.0)
		require.GreaterOrEqual(t, h.BM25Score, 0.0)
		require.LessOrEqual(t, h.BM25Score, 1.0)
		require.GreaterOrEqual(t, h.VectorScore, 0.0)
		require.LessOrEqual(t, h.VectorScore, 1.0)
	}
	require.Greater(t, hits[0].Score, hits[1].Score)
	require.InDelta(t, 1.0, hits[0].VectorScore, 1e-9)
	require.Greater(t, hits[1].VectorScore, 0.5)

	// With IncludeHistorical=true, superseded oldMem is inspectable for audit/evolution history.
	histHits, err := svc.Search(context.Background(), episodic.SearchInput{
		UserID:            userA,
		AssistantID:       asstA1,
		Query:             "Go web framework",
		IncludeHistorical: true,
	})
	require.NoError(t, err)
	require.Len(t, histHits, 3)
}
