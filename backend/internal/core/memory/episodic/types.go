package episodic

import (
	"time"

	"github.com/google/uuid"
)

const (
	ScopeAssistant      = "assistant"
	ScopeGlobalPersonal = "global_personal"
)

// Memory represents one streamlined L2 episodic memory record stored authoritatively in PostgreSQL
// and synced asynchronously to Elasticsearch via Transactional Outbox + Debezium + Kafka.
type Memory struct {
	ID             uuid.UUID  `json:"id"`
	UserID         uuid.UUID  `json:"user_id"`
	AssistantID    uuid.UUID  `json:"assistant_id"`
	Scope          string     `json:"scope"`
	Content        string     `json:"content"`
	Tags           []string   `json:"tags"`
	EventAt        *time.Time `json:"event_at,omitempty"`
	ValidFrom      time.Time  `json:"valid_from"`
	ValidTo        *time.Time `json:"valid_to,omitempty"`
	SupersededBy   *uuid.UUID `json:"superseded_by,omitempty"`
	SourceRunID    *uuid.UUID `json:"source_run_id,omitempty"`
	SourceSeqStart *int64     `json:"source_seq_start,omitempty"`
	SourceSeqEnd   *int64     `json:"source_seq_end,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// IsActive reports whether this memory is currently valid (not superseded or invalidated).
func (m Memory) IsActive() bool {
	return m.ValidTo == nil
}

// TagCount summarizes tag frequency for an assistant to encourage tag convergence in Curator prompts.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// RecordInput creates a new L2 episodic memory (optionally superseding an older conflicting memory).
type RecordInput struct {
	UserID         uuid.UUID
	AssistantID    uuid.UUID
	Scope          string
	Content        string
	Tags           []string
	EventAt        *time.Time
	SupersedesID   *uuid.UUID
	SourceRunID    *uuid.UUID
	SourceSeqStart *int64
	SourceSeqEnd   *int64
}

// UpdateInput edits an existing L2 episodic memory (or marks it invalid).
type UpdateInput struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	MemoryID    uuid.UUID
	Content     *string
	Tags        []string
	HasTags     bool
	Invalidate  bool
}

// ListFilter filters REST browsing of L2 memories (UI may filter by an existing tag).
type ListFilter struct {
	UserID            uuid.UUID
	AssistantID       uuid.UUID
	Scope             string
	Tag               string
	IncludeHistorical bool
	Limit             int
	Offset            int
}

// SearchInput drives hybrid BM25 + dense vector retrieval for L2 memories.
// NOTE: Free tags are NEVER used as hard WHERE filters for agent search; tags boost BM25 scoring.
type SearchInput struct {
	UserID            uuid.UUID
	AssistantID       uuid.UUID
	Query             string
	Scope             string // "" (assistant + own global_personal) | "assistant" | "global_personal"
	IncludeHistorical bool
	TimeFrom          *time.Time
	TimeTo            *time.Time
	TopK              int
}

// SearchHit returns a hydrated L2 memory alongside its hybrid ranking diagnostics.
type SearchHit struct {
	Memory      Memory  `json:"memory"`
	Score       float64 `json:"score"`
	BM25Score   float64 `json:"bm25_score"`
	VectorScore float64 `json:"vector_score"`
}
