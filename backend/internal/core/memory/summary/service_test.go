package summary

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

type fakeIndex struct {
	chunkID uuid.UUID
	itemID  int64
}

func (f *fakeIndex) SearchSummaryChunks(context.Context, SummarySearchQuery) ([]search.RankedHit, []search.RankedHit, error) {
	return []search.RankedHit{{ID: f.chunkID, Score: 1, Rank: 1}}, nil, nil
}

func (f *fakeIndex) SearchContextItems(context.Context, DetailSearchQuery) ([]ContextHit, error) {
	return []ContextHit{{ItemID: f.itemID, ChunkIndex: 0, Score: 2, Rank: 1}}, nil
}

func TestServiceTwoStageRecallAndEpochBoundary(t *testing.T) {
	userID, assistantID, summaryID, chunkID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	sum := Summary{
		ID: summaryID, UserID: userID, AssistantID: assistantID, Epoch: 1,
		Status: StatusReady, TimeFrom: now, TimeTo: now, SummaryMD: "# Overview\n\nfixed the API",
	}
	repo := &fakeRepo{
		summary:   sum,
		chunks:    []Chunk{{ID: chunkID, SummaryID: summaryID, UserID: userID, AssistantID: assistantID, Epoch: 1, ChunkIndex: 0, ContentMD: "fixed the API"}},
		summaries: map[uuid.UUID]Summary{summaryID: sum},
		byIDs:     []SourceItem{{ID: 7, UserID: userID, AssistantID: assistantID, Epoch: 1, ItemType: "function_call_output", SearchText: "FAIL: TestAPI", CreatedAt: now}},
	}
	svc := NewService(repo, &fakeIndex{chunkID: chunkID, itemID: 7}, nil)
	res, err := svc.SearchSummaries(context.Background(), SearchInput{UserID: userID, AssistantID: assistantID, Query: "api"})
	require.NoError(t, err)
	require.Len(t, res.Hits, 1)
	require.Equal(t, summaryID, res.Hits[0].Summary.ID)
	require.Equal(t, 2, res.Coverage.CurrentEpoch)

	detail, err := svc.SearchDetails(context.Background(), DetailInput{UserID: userID, AssistantID: assistantID, Epoch: 1, Query: "FAIL"})
	require.NoError(t, err)
	require.Equal(t, summaryID, detail.SummaryID)
	require.Len(t, detail.Items, 1)
	require.Equal(t, int64(7), detail.Items[0].ItemID)

	_, err = svc.SearchDetails(context.Background(), DetailInput{UserID: userID, AssistantID: assistantID, Epoch: 2, Query: "FAIL"})
	require.ErrorContains(t, err, "still open")
}
