package indexer

import (
	"context"
	"fmt"

	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

// BulkOp is one Elasticsearch bulk operation produced by the batch processor.
type BulkOp struct {
	Event     search.OutboxEvent
	Embedding []float32 // Populated ONLY when Event.NeedsEmbedding() is true
}

// FailedOp reports a single bulk item failure for retry scheduling in PostgreSQL.
type FailedOp struct {
	Event search.OutboxEvent
	Error string
}

// BulkWriter applies batched Elasticsearch bulk mutations (routed strictly by UserID).
type BulkWriter interface {
	BulkApply(ctx context.Context, ops []BulkOp) ([]FailedOp, error)
}

// Processor batches PostgreSQL memory_outbox_events rows, computes OpenAI Embeddings
// ONLY for events whose searchable text changed (skipping state-only patches and deletes),
// writes to Elasticsearch via Bulk API, and returns any per-item failures to the caller.
type Processor struct {
	embedder search.Embedder
	writer   BulkWriter
}

// NewProcessor constructs a batch indexing Processor.
func NewProcessor(embedder search.Embedder, writer BulkWriter) *Processor {
	return &Processor{
		embedder: embedder,
		writer:   writer,
	}
}

// ProcessBatch processes one outbox batch (typically <= 64 events) in a single
// EmbedBatch + BulkApply round, returning any per-item ES bulk failures.
func (p *Processor) ProcessBatch(ctx context.Context, events []search.OutboxEvent) ([]FailedOp, error) {
	if len(events) == 0 {
		return nil, nil
	}

	embedIndices := make([]int, 0, len(events))
	embedTexts := make([]string, 0, len(events))
	for i, ev := range events {
		if ev.NeedsEmbedding() {
			embedIndices = append(embedIndices, i)
			embedTexts = append(embedTexts, ev.EmbedText())
		}
	}

	ops := make([]BulkOp, len(events))
	for i, ev := range events {
		ops[i] = BulkOp{Event: ev}
	}

	if len(embedTexts) > 0 {
		if p.embedder == nil {
			return nil, fmt.Errorf("indexer embedder is nil for %d text-bearing events", len(embedTexts))
		}
		vecs, err := p.embedder.EmbedBatch(ctx, embedTexts)
		if err != nil {
			return nil, fmt.Errorf("embed batch: %w", err)
		}
		if len(vecs) != len(embedIndices) {
			return nil, fmt.Errorf("embedding vector count mismatch: expected %d, got %d", len(embedIndices), len(vecs))
		}
		for k, idx := range embedIndices {
			ops[idx].Embedding = vecs[k]
		}
	}

	failedOps, err := p.writer.BulkApply(ctx, ops)
	if err != nil {
		return nil, fmt.Errorf("es bulk apply: %w", err)
	}
	return failedOps, nil
}
