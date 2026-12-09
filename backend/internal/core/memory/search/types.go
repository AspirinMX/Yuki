package search

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	EventEpisodicUpsert     = "episodic.upsert"
	EventEpisodicPatchState = "episodic.patch_state"
	EventEpisodicDelete     = "episodic.delete"

	EventSummaryChunkUpsert = "summary.chunk_upsert"
	EventSummaryDelete      = "summary.delete"
	EventContextChunkUpsert = "context.chunk_upsert"
	EventContextDelete      = "context.delete"

	DefaultTopicSuffix = "index.v1"
	DefaultRRFK        = 60.0

	DefaultBM25Weight    = 0.5
	DefaultVectorWeight  = 0.5
	DefaultVectorFloor   = 0.5
	DefaultVectorMinSpan = 0.15
)

// OutboxEvent is the canonical CDC payload written into memory_outbox_events
// inside the same PostgreSQL transaction as memory mutations.
type OutboxEvent struct {
	EventID      uuid.UUID  "json:\"event_id\""
	EventType    string     "json:\"event_type\""
	ID           uuid.UUID  "json:\"id\""
	UserID       uuid.UUID  "json:\"user_id\""
	AssistantID  uuid.UUID  "json:\"assistant_id\""
	Scope        string     "json:\"scope,omitempty\""
	Content      string     "json:\"content,omitempty\""
	Tags         []string   "json:\"tags,omitempty\""
	TokenCount   int        "json:\"token_count,omitempty\""
	IsActive     bool       "json:\"is_active,omitempty\""
	EventAt      *time.Time "json:\"event_at,omitempty\""
	ValidFrom    *time.Time "json:\"valid_from,omitempty\""
	ValidTo      *time.Time "json:\"valid_to,omitempty\""
	SupersededBy *uuid.UUID "json:\"superseded_by,omitempty\""
	SeqStart     *int64     "json:\"seq_start,omitempty\""
	SeqEnd       *int64     "json:\"seq_end,omitempty\""
	CreatedAt    time.Time  "json:\"created_at\""
	UpdatedAt    time.Time  "json:\"updated_at\""

	// L3 summary/detail fields.
	SummaryID   *uuid.UUID "json:\"summary_id,omitempty\""
	Epoch       int        "json:\"epoch,omitempty\""
	ItemID      int64      "json:\"item_id,omitempty\""
	ItemType    string     "json:\"item_type,omitempty\""
	StepNo      int        "json:\"step_no,omitempty\""
	ChunkIndex  int        "json:\"chunk_index,omitempty\""
	HeadingPath []string   "json:\"heading_path,omitempty\""
	Lang        string     "json:\"lang,omitempty\""
	TimeFrom    *time.Time "json:\"time_from,omitempty\""
	TimeTo      *time.Time "json:\"time_to,omitempty\""
}

func (e OutboxEvent) NeedsEmbedding() bool {
	return e.EventType == EventEpisodicUpsert || e.EventType == EventSummaryChunkUpsert
}

func (e OutboxEvent) EmbedText() string {
	switch e.EventType {
	case EventEpisodicUpsert:
		if len(e.Tags) == 0 {
			return e.Content
		}
		return "[" + strings.Join(e.Tags, ", ") + "] " + e.Content
	case EventSummaryChunkUpsert:
		if len(e.HeadingPath) == 0 {
			return e.Content
		}
		return strings.Join(e.HeadingPath, " > ") + "\n\n" + e.Content
	default:
		return e.Content
	}
}

type RankedHit struct {
	ID    uuid.UUID
	Score float64
	Rank  int
}

type FusedResult struct {
	ID          uuid.UUID
	Score       float64
	RRFScore    float64
	BM25Score   float64
	VectorScore float64
}
