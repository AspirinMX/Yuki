package summary

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
)

const (
	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusReady      = "ready"
	StatusFailed     = "failed"
	StatusCancelled  = "cancelled"

	WorkflowName = "EpochSummaryWorkflow"
)

// WorkflowInput is the Temporal workflow input. The workflow itself only
// carries identifiers and the epoch; source items are loaded by the activity.
type WorkflowInput struct {
	UserID      uuid.UUID "json:\"user_id\""
	AssistantID uuid.UUID "json:\"assistant_id\""
	Epoch       int       "json:\"epoch\""
}

// WorkflowIDForEpoch is deterministic so repeated epoch-close signals cannot
// create duplicate summary workflows.
func WorkflowIDForEpoch(assistantID uuid.UUID, epoch int) string {
	return "epoch-summary:" + assistantID.String() + ":" + strconv.Itoa(epoch)
}

// Starter starts the independent Temporal summary workflow. It is implemented
// by adapter/temporal and consumed by compact/reset.
type Starter interface {
	StartEpochSummary(ctx context.Context, userID, assistantID uuid.UUID, epoch int) error
}

// Runner executes one epoch summary job inside a Temporal activity.
type Runner interface {
	RunEpoch(ctx context.Context, userID, assistantID uuid.UUID, epoch int) error
}

// Summary is the authoritative PG record for one closed epoch.
type Summary struct {
	ID            uuid.UUID  "json:\"id\""
	UserID        uuid.UUID  "json:\"user_id\""
	AssistantID   uuid.UUID  "json:\"assistant_id\""
	Epoch         int        "json:\"epoch\""
	FromItemID    int64      "json:\"from_item_id\""
	ToItemID      int64      "json:\"to_item_id\""
	FromSeq       *int64     "json:\"from_seq,omitempty\""
	ToSeq         *int64     "json:\"to_seq,omitempty\""
	TimeFrom      time.Time  "json:\"time_from\""
	TimeTo        time.Time  "json:\"time_to\""
	Status        string     "json:\"status\""
	Attempts      int        "json:\"attempts\""
	SummaryMD     string     "json:\"summary_md\""
	SummaryText   string     "json:\"summary_text\""
	Lang          string     "json:\"lang\""
	SourceTokens  int        "json:\"source_tokens\""
	SummaryTokens int        "json:\"summary_tokens\""
	Model         string     "json:\"model\""
	ErrorMessage  string     "json:\"error_message\""
	CreatedAt     time.Time  "json:\"created_at\""
	UpdatedAt     time.Time  "json:\"updated_at\""
	StartedAt     *time.Time "json:\"started_at,omitempty\""
	FinishedAt    *time.Time "json:\"finished_at,omitempty\""
	IndexedAt     *time.Time "json:\"indexed_at,omitempty\""
}

// Chunk is one Markdown slice of a summary.
type Chunk struct {
	ID          uuid.UUID "json:\"id\""
	SummaryID   uuid.UUID "json:\"summary_id\""
	UserID      uuid.UUID "json:\"user_id\""
	AssistantID uuid.UUID "json:\"assistant_id\""
	Epoch       int       "json:\"epoch\""
	ChunkIndex  int       "json:\"chunk_index\""
	HeadingPath []string  "json:\"heading_path\""
	ContentMD   string    "json:\"content_md\""
	ContentText string    "json:\"content_text\""
	TokenCount  int       "json:\"token_count\""
	TimeFrom    time.Time "json:\"time_from\""
	TimeTo      time.Time "json:\"time_to\""
	Lang        string    "json:\"lang\""
	CreatedAt   time.Time "json:\"created_at\""
}

// Coverage describes which epochs are searchable.
type Coverage struct {
	CurrentEpoch        int   "json:\"current_epoch\""
	LastSummarizedEpoch int   "json:\"last_summarized_epoch\""
	LastIndexedEpoch    int   "json:\"last_indexed_epoch\""
	PendingEpochs       []int "json:\"pending_epochs\""
}

type SearchInput struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	Query       string
	TimeFrom    *time.Time
	TimeTo      *time.Time
	Limit       int
}

type SummaryHit struct {
	Summary Summary "json:\"summary\""
	Chunks  []Chunk "json:\"chunks\""
	Score   float64 "json:\"score\""
}

type SearchResult struct {
	Hits     []SummaryHit "json:\"hits\""
	Coverage Coverage     "json:\"coverage\""
}

type DetailInput struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	Epoch       int
	Query       string
	Limit       int
}

type DetailItem struct {
	ItemID     int64     "json:\"item_id\""
	ItemType   string    "json:\"item_type\""
	StepNo     int       "json:\"step_no\""
	Score      float64   "json:\"score\""
	Content    string    "json:\"content\""
	TokenCount int       "json:\"token_count\""
	CreatedAt  time.Time "json:\"created_at\""
}

type DetailResult struct {
	Epoch     int          "json:\"epoch\""
	SummaryID uuid.UUID    "json:\"summary_id\""
	Items     []DetailItem "json:\"items\""
	Coverage  Coverage     "json:\"coverage\""
}

// SourceItem is one context_items row loaded for summary generation.
type SourceItem struct {
	ID          int64           "json:\"id\""
	UserID      uuid.UUID       "json:\"user_id\""
	AssistantID uuid.UUID       "json:\"assistant_id\""
	Epoch       int             "json:\"epoch\""
	StepNo      int             "json:\"step_no\""
	ItemType    string          "json:\"item_type\""
	ModelName   string          "json:\"model_name\""
	Payload     json.RawMessage "json:\"payload\""
	SearchText  string          "json:\"search_text\""
	TokenCount  int             "json:\"token_count\""
	CreatedAt   time.Time       "json:\"created_at\""
}

// ItemChunk is one searchable detail chunk derived from a context item.
type ItemChunk struct {
	ItemID     int64     "json:\"item_id\""
	ChunkIndex int       "json:\"chunk_index\""
	Content    string    "json:\"content\""
	TokenCount int       "json:\"token_count\""
	ItemType   string    "json:\"item_type\""
	StepNo     int       "json:\"step_no\""
	CreatedAt  time.Time "json:\"created_at\""
}

// GeneratedChunk is one Markdown summary slice before persistence.
type GeneratedChunk struct {
	Index       int
	HeadingPath []string
	ContentMD   string
	ContentText string
	TokenCount  int
}

// LLMRequest is the narrow generation request used by the summary worker.
type LLMRequest struct {
	Model           string
	Instructions    string
	Input           string
	MaxOutputTokens int
	ReasoningEffort domain.ReasoningEffort
	PromptCacheKey  string
}

type LLMClient interface {
	Generate(ctx context.Context, req LLMRequest) (string, error)
}

// WorkerConfig controls summary map-reduce and output size.
type WorkerConfig struct {
	Model                  string
	ReasoningEffort        domain.ReasoningEffort
	ModelResolver          func(ctx context.Context) (string, domain.ReasoningEffort)
	MaxSourceTokens        int
	MaxSegmentOutputTokens int
	MaxSummaryOutputTokens int
}

// ContextHit is one detail-search chunk hit. ItemID is the PG context_items.id.
type ContextHit struct {
	ItemID     int64
	ChunkIndex int
	Score      float64
	Rank       int
}

// SummarySearchQuery drives first-stage ES retrieval.
type SummarySearchQuery struct {
	UserID         uuid.UUID
	AssistantID    uuid.UUID
	QueryText      string
	QueryVector    []float32
	TimeFrom       *time.Time
	TimeTo         *time.Time
	CandidateLimit int
}

// DetailSearchQuery drives second-stage ES retrieval within one epoch.
type DetailSearchQuery struct {
	UserID         uuid.UUID
	AssistantID    uuid.UUID
	Epoch          int
	QueryText      string
	CandidateLimit int
}
