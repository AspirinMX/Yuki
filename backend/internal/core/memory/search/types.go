package search

import (
	"time"

	"github.com/google/uuid"
)

const (
	EventEpisodicUpsert     = "episodic.upsert"
	EventEpisodicPatchState = "episodic.patch_state"
	EventEpisodicDelete     = "episodic.delete"
	EventArchiveChunkUpsert = "archive.chunk_upsert"
	EventArchiveDocDelete   = "archive.doc_delete"

	DefaultTopicSuffix = "index.v1"
	DefaultRRFK        = 60.0
)

// OutboxEvent is the canonical CDC payload written into memory_outbox_events inside the
// same PostgreSQL transaction as memory mutations, streamed by Debezium into Kafka.
type OutboxEvent struct {
	EventID        uuid.UUID  `json:"event_id"`
	EventType      string     `json:"event_type"`
	ID             uuid.UUID  `json:"id"`
	UserID         uuid.UUID  `json:"user_id"`
	AssistantID    uuid.UUID  `json:"assistant_id"`
	DocID          *uuid.UUID `json:"doc_id,omitempty"`
	Scope          string     `json:"scope,omitempty"`
	SourceType     string     `json:"source_type,omitempty"`
	AssetID        *uuid.UUID `json:"asset_id,omitempty"`
	Title          string     `json:"title,omitempty"`
	SourceURL      string     `json:"source_url,omitempty"`
	ChunkIndex     int        `json:"chunk_index,omitempty"`
	SeqStart       *int64     `json:"seq_start,omitempty"`
	SeqEnd         *int64     `json:"seq_end,omitempty"`
	Content        string     `json:"content,omitempty"`
	Tags           []string   `json:"tags,omitempty"`
	TokenCount     int        `json:"token_count,omitempty"`
	IsActive       bool       `json:"is_active,omitempty"`
	EventAt        *time.Time `json:"event_at,omitempty"`
	ValidFrom      *time.Time `json:"valid_from,omitempty"`
	ValidTo        *time.Time `json:"valid_to,omitempty"`
	SupersededBy   *uuid.UUID `json:"superseded_by,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// NeedsEmbedding reports whether this outbox event changed searchable text and requires
// computing a fresh dense embedding vector before indexing into Elasticsearch.
func (e OutboxEvent) NeedsEmbedding() bool {
	return e.EventType == EventEpisodicUpsert || e.EventType == EventArchiveChunkUpsert
}

// EmbedText builds the canonical text fed to OpenAI Embeddings for an indexable event.
func (e OutboxEvent) EmbedText() string {
	switch e.EventType {
	case EventEpisodicUpsert:
		if len(e.Tags) == 0 {
			return e.Content
		}
		out := "["
		for i, t := range e.Tags {
			if i > 0 {
				out += ", "
			}
			out += t
		}
		return out + "] " + e.Content
	case EventArchiveChunkUpsert:
		if e.Title == "" {
			return e.Content
		}
		return e.Title + "\n\n" + e.Content
	default:
		return e.Content
	}
}

// RankedHit represents one retrieval signal candidate (BM25 or kNN vector).
type RankedHit struct {
	ID    uuid.UUID
	Score float64
	Rank  int // 1-based rank; if 0, slice index + 1 is used
}

// FusedResult combines BM25 and vector rankings via Reciprocal Rank Fusion.
type FusedResult struct {
	ID          uuid.UUID
	RRFScore    float64
	BM25Score   float64
	VectorScore float64
}
