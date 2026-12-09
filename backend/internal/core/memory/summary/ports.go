package summary

import (
	"context"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

// Repository is the authoritative PostgreSQL store and outbox writer for L3.
type Repository interface {
	Get(ctx context.Context, userID, assistantID uuid.UUID, epoch int) (Summary, error)
	GetByID(ctx context.Context, userID, summaryID uuid.UUID) (Summary, error)
	ListPending(ctx context.Context, limit, maxAttempts int) ([]WorkflowInput, error)
	BeginAttempt(ctx context.Context, userID, assistantID uuid.UUID, epoch int) (Summary, bool, error)
	LoadItems(ctx context.Context, userID, assistantID uuid.UUID, epoch int) ([]SourceItem, error)
	Complete(ctx context.Context, in CompleteInput) error
	Cancel(ctx context.Context, userID, assistantID uuid.UUID, epoch int, reason string) error
	Fail(ctx context.Context, userID, assistantID uuid.UUID, epoch int, cause string) error
	Coverage(ctx context.Context, userID, assistantID uuid.UUID) (Coverage, error)
	GetSummaryChunksByIDs(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) ([]Chunk, map[uuid.UUID]Summary, error)
	SearchSummariesFallback(ctx context.Context, in SearchInput) ([]SummaryHit, error)
	GetItemsByIDs(ctx context.Context, userID, assistantID uuid.UUID, epoch int, ids []int64) ([]SourceItem, error)
	SearchDetailsFallback(ctx context.Context, in DetailInput) ([]SourceItem, error)
}

// CompleteInput is the transactional result of one summary generation.
type CompleteInput struct {
	Summary    Summary
	Chunks     []Chunk
	ItemChunks []ItemChunk
	ItemTexts  map[int64]string
	Events     []search.OutboxEvent
}

// SearchIndex abstracts Elasticsearch for summary chunks and detail chunks.
type SearchIndex interface {
	SearchSummaryChunks(ctx context.Context, q SummarySearchQuery) (bm25Hits, vecHits []search.RankedHit, err error)
	SearchContextItems(ctx context.Context, q DetailSearchQuery) ([]ContextHit, error)
}
