package archive

import (
	"context"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

// Repository abstracts authoritative PostgreSQL storage for archive_documents, archive_chunks,
// and atomic memory_outbox_events emission.
type Repository interface {
	FindByChecksum(ctx context.Context, userID, assistantID uuid.UUID, sourceType, checksum string) (Document, bool, error)
	CreateDocumentWithChunksAndOutbox(ctx context.Context, doc Document, chunks []Chunk, events []search.OutboxEvent) (Document, error)
	GetDocument(ctx context.Context, userID, docID uuid.UUID) (Document, error)
	ListDocuments(ctx context.Context, filter ListDocumentsFilter) ([]Document, error)
	DeleteDocumentWithOutbox(ctx context.Context, userID, assistantID, docID uuid.UUID, event search.OutboxEvent) error
	GetChunksByIDs(ctx context.Context, userID uuid.UUID, chunkIDs []uuid.UUID) ([]Chunk, map[uuid.UUID]Document, error)
	GetNeighborChunks(ctx context.Context, userID uuid.UUID, pairs []DocChunkIndex) ([]Chunk, error)
	GetArchivedUntilSeq(ctx context.Context, userID, assistantID uuid.UUID) (int64, error)
	AdvanceArchivedUntilSeq(ctx context.Context, userID, assistantID uuid.UUID, newSeq int64) error
	FallbackSearch(ctx context.Context, in SearchInput) ([]Chunk, map[uuid.UUID]Document, error)
}

// DocChunkIndex identifies a specific (doc_id, chunk_index) for neighbor expansion.
type DocChunkIndex struct {
	DocID      uuid.UUID
	ChunkIndex int
}

// SearchQuery carries ES retrieval parameters strictly routed by UserID.
type SearchQuery struct {
	UserID         uuid.UUID
	AssistantID    uuid.UUID
	QueryText      string
	QueryVector    []float32
	SourceType     string
	DocID          *uuid.UUID
	Scope          string
	CandidateLimit int
}

// SearchIndex abstracts Elasticsearch v8 hybrid retrieval for archive_chunks.
type SearchIndex interface {
	SearchArchive(ctx context.Context, q SearchQuery) (bm25Hits []search.RankedHit, vecHits []search.RankedHit, err error)
}

// TimelineReader reads chronological assistant messages for incremental L3 timeline archival.
type TimelineReader interface {
	ListTimelineTurns(ctx context.Context, userID, assistantID uuid.UUID, fromSeq, toSeq int64, limit int) ([]search.TimelineTurn, error)
}

// VisualDocumentExtractor extracts searchable text & OCR from images and PDFs stored in RustFS
// using OpenAI Responses API Base64 Data URI input. Audio/video are intentionally excluded in Phase 2.
type VisualDocumentExtractor interface {
	ExtractVisualDocument(ctx context.Context, userID, assetID uuid.UUID) (extractedText, filename, mimeType string, err error)
}
