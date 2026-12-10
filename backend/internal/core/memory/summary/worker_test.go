package summary

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

type fakeRepo struct {
	summary   Summary
	hasNext   bool
	items     []SourceItem
	completed *CompleteInput
	cancelled bool
	failed    string
	chunks    []Chunk
	summaries map[uuid.UUID]Summary
	byIDs     []SourceItem
}

func (f *fakeRepo) Get(context.Context, uuid.UUID, uuid.UUID, int) (Summary, error) {
	return f.summary, nil
}
func (f *fakeRepo) GetByID(context.Context, uuid.UUID, uuid.UUID) (Summary, error) {
	return f.summary, nil
}
func (f *fakeRepo) ClaimNextPending(context.Context, int) (Summary, bool, error) {
	if !f.hasNext {
		return Summary{}, false, nil
	}
	f.hasNext = false
	return f.summary, true, nil
}
func (f *fakeRepo) BeginAttempt(context.Context, uuid.UUID, uuid.UUID, int) (Summary, bool, error) {
	return f.summary, true, nil
}
func (f *fakeRepo) LoadItems(context.Context, uuid.UUID, uuid.UUID, int) ([]SourceItem, error) {
	return f.items, nil
}
func (f *fakeRepo) Complete(_ context.Context, in CompleteInput) error {
	f.completed = &in
	return nil
}
func (f *fakeRepo) Cancel(context.Context, uuid.UUID, uuid.UUID, int, string) error {
	f.cancelled = true
	return nil
}
func (f *fakeRepo) Fail(_ context.Context, _, _ uuid.UUID, _ int, cause string) error {
	f.failed = cause
	return nil
}
func (f *fakeRepo) Coverage(context.Context, uuid.UUID, uuid.UUID) (Coverage, error) {
	return Coverage{CurrentEpoch: 2, LastSummarizedEpoch: 1}, nil
}
func (f *fakeRepo) GetSummaryChunksByIDs(context.Context, uuid.UUID, []uuid.UUID) ([]Chunk, map[uuid.UUID]Summary, error) {
	return f.chunks, f.summaries, nil
}
func (f *fakeRepo) SearchSummariesFallback(context.Context, SearchInput) ([]SummaryHit, error) {
	return nil, nil
}
func (f *fakeRepo) GetItemsByIDs(context.Context, uuid.UUID, uuid.UUID, int, []int64) ([]SourceItem, error) {
	if f.byIDs != nil {
		return f.byIDs, nil
	}
	return f.items, nil
}
func (f *fakeRepo) SearchDetailsFallback(context.Context, DetailInput) ([]SourceItem, error) {
	return f.items, nil
}

type fakeLLM struct {
	calls []LLMRequest
}

func (f *fakeLLM) Generate(_ context.Context, req LLMRequest) (string, error) {
	f.calls = append(f.calls, req)
	if strings.Contains(req.Instructions, "merge partial") {
		return "# Merged\n\nMerged work log.", nil
	}
	return "# Overview\n\nThe user fixed the API and verified the tests.", nil
}

func TestWorkerBuildsSummaryChunksAndDetailEvents(t *testing.T) {
	userID, assistantID, summaryID := uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	items := []SourceItem{
		{ID: 1, UserID: userID, AssistantID: assistantID, Epoch: 1, StepNo: 1, ItemType: "user_message", SearchText: "fix the API", CreatedAt: now},
		{ID: 2, UserID: userID, AssistantID: assistantID, Epoch: 1, StepNo: 1, ItemType: "reasoning", Payload: []byte("{\"type\":\"reasoning\",\"summary\":[{\"type\":\"summary_text\",\"text\":\"checked handlers\"}],\"encrypted_content\":\"cipher\"}"), CreatedAt: now},
		{ID: 3, UserID: userID, AssistantID: assistantID, Epoch: 1, StepNo: 2, ItemType: "function_call_output", SearchText: "FAIL: TestAPI", CreatedAt: now},
	}
	repo := &fakeRepo{
		summary: Summary{ID: summaryID, UserID: userID, AssistantID: assistantID, Epoch: 1, TimeFrom: now, TimeTo: now},
		items:   items,
	}
	llm := &fakeLLM{}
	worker := NewWorker(repo, llm, WorkerConfig{MaxSourceTokens: 12, MaxSegmentOutputTokens: 64, MaxSummaryOutputTokens: 128})
	require.NoError(t, worker.RunEpoch(context.Background(), userID, assistantID, 1))
	require.NotNil(t, repo.completed)
	require.Equal(t, StatusReady, repo.completed.Summary.Status)
	require.Contains(t, repo.completed.Summary.SummaryMD, "Merged")
	require.NotEmpty(t, repo.completed.Chunks)
	require.NotEmpty(t, repo.completed.Events)
	require.NotEmpty(t, repo.completed.ItemChunks)
	for _, c := range repo.completed.ItemChunks {
		require.NotEqual(t, "reasoning", c.ItemType)
	}
	require.Contains(t, repo.completed.ItemTexts, int64(1))
	require.NotContains(t, repo.completed.ItemTexts, int64(2))
	require.Greater(t, len(llm.calls), 1)
	var sawSummary, sawContext bool
	for _, ev := range repo.completed.Events {
		switch ev.EventType {
		case search.EventSummaryChunkUpsert:
			sawSummary = true
		case search.EventContextChunkUpsert:
			sawContext = true
		}
	}
	require.True(t, sawSummary)
	require.True(t, sawContext)
}

func TestWorkerClaimAndRunNext(t *testing.T) {
	userID, assistantID, summaryID := uuid.New(), uuid.New(), uuid.New()
	now := time.Now().UTC()
	repo := &fakeRepo{
		summary: Summary{ID: summaryID, UserID: userID, AssistantID: assistantID, Epoch: 2, TimeFrom: now, TimeTo: now},
		hasNext: true,
		items: []SourceItem{
			{ID: 10, UserID: userID, AssistantID: assistantID, Epoch: 2, StepNo: 1, ItemType: "user_message", SearchText: "ship release", CreatedAt: now},
		},
	}
	llm := &fakeLLM{}
	worker := NewWorker(repo, llm, WorkerConfig{})

	claimed, err := worker.ClaimAndRunNext(context.Background(), 3)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NotNil(t, repo.completed)
	require.Equal(t, StatusReady, repo.completed.Summary.Status)
	require.Len(t, llm.calls, 1)
	require.Equal(t, userID, llm.calls[0].UserID)
	require.Equal(t, assistantID, llm.calls[0].AssistantID)

	claimed, err = worker.ClaimAndRunNext(context.Background(), 3)
	require.NoError(t, err)
	require.False(t, claimed)
}
