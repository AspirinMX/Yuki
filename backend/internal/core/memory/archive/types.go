package archive

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	ScopeAssistant = "assistant"
	ScopeUserVault = "user_vault"

	SourceTimelineSegment = "timeline_segment"
	SourceUploadedFile    = "uploaded_file"
	SourceVisualDocument  = "visual_document" // Unified Image + PDF derived text (audio/video deferred)
	SourceWebSnapshot     = "web_snapshot"
	SourceNote            = "note"

	IngestStatusPending    = "pending"
	IngestStatusProcessing = "processing"
	IngestStatusReady      = "ready"
	IngestStatusFailed     = "failed"
)

// Document is the parent metadata record for an archived dialogue segment, file, visual asset,
// web snapshot, or note stored authoritatively in PostgreSQL.
type Document struct {
	ID           uuid.UUID       `json:"id"`
	UserID       uuid.UUID       `json:"user_id"`
	AssistantID  uuid.UUID       `json:"assistant_id"`
	Scope        string          `json:"scope"`
	SourceType   string          `json:"source_type"`
	AssetID      *uuid.UUID      `json:"asset_id,omitempty"`
	Title        string          `json:"title"`
	SourceURL    string          `json:"source_url,omitempty"`
	SeqStart     *int64          `json:"seq_start,omitempty"`
	SeqEnd       *int64          `json:"seq_end,omitempty"`
	Checksum     string          `json:"checksum,omitempty"`
	ChunkCount   int             `json:"chunk_count"`
	IngestStatus string          `json:"ingest_status"`
	ErrorMessage string          `json:"error_message,omitempty"`
	Metadata     json.RawMessage `json:"metadata,omitempty"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

// Chunk is one immutable, ordered text slice belonging to a Document.
type Chunk struct {
	ID          uuid.UUID       `json:"id"`
	UserID      uuid.UUID       `json:"user_id"`
	DocID       uuid.UUID       `json:"doc_id"`
	AssistantID uuid.UUID       `json:"assistant_id"`
	Scope       string          `json:"scope"`
	ChunkIndex  int             `json:"chunk_index"`
	Content     string          `json:"content"`
	TokenCount  int             `json:"token_count"`
	Metadata    json.RawMessage `json:"metadata,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
}

// IngestTextInput ingests a plain text, Markdown, code, note, or web snapshot into L3 archive.
type IngestTextInput struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	Scope       string
	SourceType  string
	AssetID     *uuid.UUID
	Title       string
	SourceURL   string
	Content     string
}

// IngestVisualInput ingests an image or PDF stored in RustFS via the unified Responses API extractor.
type IngestVisualInput struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	Scope       string
	AssetID     uuid.UUID
	Title       string
}

// ListDocumentsFilter filters UI listing of L3 archive documents.
type ListDocumentsFilter struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	SourceType  string
	Limit       int
	Offset      int
}

// SearchInput drives hybrid BM25 + dense vector search across L3 archive chunks.
type SearchInput struct {
	UserID          uuid.UUID
	AssistantID     uuid.UUID
	Query           string
	SourceType      string
	DocID           *uuid.UUID
	Scope           string
	ExpandNeighbors bool
	TopK            int
}

// SearchHit returns a matched chunk enriched with parent document metadata and optional neighbors.
type SearchHit struct {
	Chunk       Chunk      `json:"chunk"`
	DocTitle    string     `json:"doc_title"`
	SourceType  string     `json:"source_type"`
	SourceURL   string     `json:"source_url,omitempty"`
	AssetID     *uuid.UUID `json:"asset_id,omitempty"`
	SeqStart    *int64     `json:"seq_start,omitempty"`
	SeqEnd      *int64     `json:"seq_end,omitempty"`
	Expanded    string     `json:"expanded_content,omitempty"`
	Score       float64    `json:"score"`
	BM25Score   float64    `json:"bm25_score"`
	VectorScore float64    `json:"vector_score"`
}
