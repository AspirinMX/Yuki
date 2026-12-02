package indexer_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/id"
)

type stubEmbedder struct {
	calls atomic.Int32
	texts []string
}

func (s *stubEmbedder) EmbedQuery(_ context.Context, _ string) ([]float32, error) {
	return []float32{0.1, 0.2}, nil
}

func (s *stubEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float32, error) {
	s.calls.Add(1)
	s.texts = append(s.texts, texts...)
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = []float32{0.5, 0.5}
	}
	return out, nil
}

func (s *stubEmbedder) Model() string   { return "text-embedding-3-small" }
func (s *stubEmbedder) Dimensions() int { return 2 }

type stubWriter struct {
	bulkCalls atomic.Int32
	lastOps   []indexer.BulkOp
	failFirst bool
}

func (w *stubWriter) BulkApply(_ context.Context, ops []indexer.BulkOp) ([]indexer.FailedOp, error) {
	w.bulkCalls.Add(1)
	w.lastOps = ops
	if w.failFirst && len(ops) > 0 {
		return []indexer.FailedOp{{Event: ops[0].Event, Error: "mapping rejected"}}, nil
	}
	return nil, nil
}

type stubDLQ struct {
	items []indexer.FailedOp
}

func (d *stubDLQ) PublishDLQ(_ context.Context, failed []indexer.FailedOp) error {
	d.items = append(d.items, failed...)
	return nil
}

func TestProcessorSkipsEmbeddingForStatePatchAndDeletesAndRoutesDLQ(t *testing.T) {
	emb := &stubEmbedder{}
	writer := &stubWriter{failFirst: true}
	dlq := &stubDLQ{}
	proc := indexer.NewProcessor(emb, writer, dlq)

	uid := id.New()
	aid := id.New()

	events := []search.OutboxEvent{
		{
			EventID:     id.New(),
			EventType:   search.EventEpisodicUpsert,
			ID:          id.New(),
			UserID:      uid,
			AssistantID: aid,
			Content:     "User prefers Gin framework",
			Tags:        []string{"golang", "偏好"},
			IsActive:    true,
		},
		{
			EventID:     id.New(),
			EventType:   search.EventEpisodicPatchState,
			ID:          id.New(),
			UserID:      uid,
			AssistantID: aid,
			IsActive:    false,
		},
		{
			EventID:     id.New(),
			EventType:   search.EventEpisodicDelete,
			ID:          id.New(),
			UserID:      uid,
			AssistantID: aid,
		},
	}

	require.NoError(t, proc.ProcessBatch(context.Background(), events))
	// Only 1 text-bearing event needed an embedding; patch_state and delete incurred ZERO embedding calls!
	require.Equal(t, int32(1), emb.calls.Load())
	require.Len(t, emb.texts, 1)
	require.Contains(t, emb.texts[0], "[golang, 偏好]")
	require.Equal(t, int32(1), writer.bulkCalls.Load())
	require.Len(t, writer.lastOps, 3)
	require.NotEmpty(t, writer.lastOps[0].Embedding)
	require.Empty(t, writer.lastOps[1].Embedding)
	require.Empty(t, writer.lastOps[2].Embedding)
	require.Len(t, dlq.items, 1)
	require.Equal(t, "mapping rejected", dlq.items[0].Error)
}
