package elasticsearch_test

import (
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/elasticsearch"
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/id"
)

func TestSearchTombstonesSurviveLateUpserts(t *testing.T) {
	endpoint := os.Getenv("YUKI_TEST_DELETION_ES")
	if endpoint == "" {
		t.Skip("set YUKI_TEST_DELETION_ES to a disposable Elasticsearch cluster")
	}
	ctx := t.Context()
	suffix := id.New().String()
	epiIndex, archiveIndex := "test-episodic-"+suffix, "test-archive-"+suffix
	c, err := elasticsearch.NewClient(elasticsearch.Config{Addresses: []string{endpoint}, EpisodicIndex: epiIndex, ArchiveIndex: archiveIndex, EmbeddingDims: 4})
	require.NoError(t, err)
	require.NoError(t, c.EnsureIndices(ctx))
	require.NoError(t, c.EnsureIndices(ctx)) // Exercise updating the existing strict mapping.
	user, assistant, docID := id.New(), id.New(), id.New()
	memory := search.OutboxEvent{ID: id.New(), UserID: user, AssistantID: assistant, EventType: search.EventEpisodicUpsert, Scope: episodic.ScopeAssistant, Content: "durable memory", IsActive: true, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	chunk := search.OutboxEvent{ID: id.New(), UserID: user, AssistantID: assistant, DocID: &docID, EventType: search.EventArchiveChunkUpsert, Scope: archive.ScopeAssistant, Content: "durable archive", CreatedAt: time.Now()}
	deletedMemory, deletedChunk := memory, chunk
	deletedMemory.EventType = search.EventEpisodicDelete
	deletedChunk.EventType = search.EventArchiveChunkDelete
	apply := func(events ...search.OutboxEvent) {
		t.Helper()
		var ops []indexer.BulkOp
		for _, event := range events {
			op := indexer.BulkOp{Event: event}
			if event.NeedsEmbedding() {
				op.Embedding = []float32{1, 0, 0, 0}
			}
			ops = append(ops, op)
		}
		failed, err := c.BulkApply(ctx, ops)
		require.NoError(t, err)
		require.Empty(t, failed)
	}
	apply(deletedMemory, deletedChunk) // A deletion can arrive first.
	apply(memory, chunk)
	activeMemory := memory
	activeMemory.ID = id.New()
	activeChunk := chunk
	activeChunk.ID = id.New()
	apply(activeMemory, activeChunk)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/"+epiIndex+","+archiveIndex+"/_refresh", nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	bm, knn, err := c.SearchEpisodic(ctx, episodic.SearchQuery{UserID: user, AssistantID: assistant, IncludeHistorical: true, QueryText: "durable", QueryVector: []float32{1, 0, 0, 0}})
	require.NoError(t, err)
	require.Len(t, bm, 1)
	require.Len(t, knn, 1)
	require.Equal(t, activeMemory.ID, bm[0].ID)
	require.Equal(t, activeMemory.ID, knn[0].ID)
	bm, knn, err = c.SearchArchive(ctx, archive.SearchQuery{UserID: user, AssistantID: assistant, QueryText: "durable", QueryVector: []float32{1, 0, 0, 0}})
	require.NoError(t, err)
	require.Len(t, bm, 1)
	require.Len(t, knn, 1)
	require.Equal(t, activeChunk.ID, bm[0].ID)
	require.Equal(t, activeChunk.ID, knn[0].ID)
}
