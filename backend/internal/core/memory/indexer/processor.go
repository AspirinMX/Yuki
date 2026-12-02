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

// FailedOp reports a single bulk item failure for DLQ routing.
type FailedOp struct {
	Event search.OutboxEvent
	Error string
}

// BulkWriter applies batched Elasticsearch bulk mutations (routed strictly by UserID).
type BulkWriter interface {
	BulkApply(ctx context.Context, ops []BulkOp) ([]FailedOp, error)
}

// DLQPublisher writes unrecoverable events to yuki.memory.index.dlq for alerting and replay.
type DLQPublisher interface {
	PublishDLQ(ctx context.Context, failed []FailedOp) error
}

// Processor batches CDC outbox events from Kafka, computes OpenAI Embeddings ONLY for
// events whose searchable text changed (skipping state-only patches and deletes),
// writes to Elasticsearch via Bulk API, and routes failed items to the DLQ.
type Processor struct {
	embedder search.Embedder
	writer   BulkWriter
	dlq      DLQPublisher
}

// NewProcessor constructs a batch indexing Processor.
func NewProcessor(embedder search.Embedder, writer BulkWriter, dlq DLQPublisher) *Processor {
	return &Processor{
		embedder: embedder,
		writer:   writer,
		dlq:      dlq,
	}
}

// ProcessBatch processes one Kafka batch (typically <= 64 events) in a single EmbedBatch + BulkApply round.
func (p *Processor) ProcessBatch(ctx context.Context, events []search.OutboxEvent) error {
	if len(events) == 0 {
		return nil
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
			return fmt.Errorf("indexer embedder is nil for %d text-bearing events", len(embedTexts))
		}
		vecs, err := p.embedder.EmbedBatch(ctx, embedTexts)
		if err != nil {
			// If embedding fails for the entire batch, publish to DLQ when available or return for retry.
			if p.dlq != nil {
				failed := make([]FailedOp, 0, len(events))
				for _, ev := range events {
					failed = append(failed, FailedOp{Event: ev, Error: "embed_batch: " + err.Error()})
				}
				_ = p.dlq.PublishDLQ(ctx, failed)
			}
			return fmt.Errorf("embed batch: %w", err)
		}
		if len(vecs) != len(embedIndices) {
			return fmt.Errorf("embedding vector count mismatch: expected %d, got %d", len(embedIndices), len(vecs))
		}
		for k, idx := range embedIndices {
			ops[idx].Embedding = vecs[k]
		}
	}

	failedOps, err := p.writer.BulkApply(ctx, ops)
	if err != nil {
		if p.dlq != nil {
			failed := make([]FailedOp, 0, len(events))
			for _, ev := range events {
				failed = append(failed, FailedOp{Event: ev, Error: "es_bulk: " + err.Error()})
			}
			_ = p.dlq.PublishDLQ(ctx, failed)
		}
		return fmt.Errorf("es bulk apply: %w", err)
	}

	if len(failedOps) > 0 && p.dlq != nil {
		if dlqErr := p.dlq.PublishDLQ(ctx, failedOps); dlqErr != nil {
			return fmt.Errorf("publish %d failed ops to dlq: %w", len(failedOps), dlqErr)
		}
	}
	return nil
}
