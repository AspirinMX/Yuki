package indexer_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/id"
)

func TestProcessorEmbedsSummaryChunksButNotContextChunks(t *testing.T) {
	emb := &stubEmbedder{}
	writer := &stubWriter{}
	proc := indexer.NewProcessor(emb, writer)
	uid, aid := id.New(), id.New()
	summaryID := id.New()
	events := []search.OutboxEvent{
		{EventID: id.New(), EventType: search.EventSummaryChunkUpsert, ID: id.New(), UserID: uid, AssistantID: aid, SummaryID: &summaryID, Content: "fixed API", IsActive: true},
		{EventID: id.New(), EventType: search.EventContextChunkUpsert, ID: id.New(), UserID: uid, AssistantID: aid, ItemID: 7, Content: "raw tool output", IsActive: true},
	}
	failed, err := proc.ProcessBatch(context.Background(), events)
	require.NoError(t, err)
	require.Empty(t, failed)
	require.Equal(t, int32(1), emb.calls.Load())
	require.Len(t, emb.texts, 1)
	require.Contains(t, emb.texts[0], "fixed API")
	require.Len(t, writer.lastOps, 2)
	require.NotEmpty(t, writer.lastOps[0].Embedding)
	require.Empty(t, writer.lastOps[1].Embedding)
}
