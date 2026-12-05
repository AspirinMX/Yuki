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
	EventArchiveChunkDelete = "archive.chunk_delete"

	DefaultTopicSuffix = "index.v1"
	DefaultRRFK        = 60.0

	// DefaultBM25Weight and DefaultVectorWeight balance normalized keyword (BM25)
	// and semantic vector (kNN) scores onto a unified [0, 1] scale.
	DefaultBM25Weight   = 0.5
	DefaultVectorWeight = 0.5

	// DefaultVectorFloor is Elasticsearch dense_vector cosine similarity's zero-cosine
	// baseline: ES maps cos(a, b) in [-1, 1] to _score = (1 + cos) / 2 in [0, 1], so
	// 0.5 corresponds to orthogonal (unrelated) vectors.
	DefaultVectorFloor = 0.5

	// DefaultVectorMinSpan guards against amplifying pure low-cosine noise to 1.0 when
	// no candidate is semantically close (0.15 in ES score space == cos 0.30).
	DefaultVectorMinSpan = 0.15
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

// FusedResult combines keyword (BM25) and dense vector rankings into one candidate result.
// When produced by FuseNormalized, Score, BM25Score, and VectorScore are all normalized to [0, 1].
type FusedResult struct {
	ID          uuid.UUID
	Score       float64
	RRFScore    float64
	BM25Score   float64
	VectorScore float64
}
