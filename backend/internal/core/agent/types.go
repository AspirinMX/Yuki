package agent

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
)

// ContentPart represents a typed Responses API message content part.
type ContentPart struct {
	Type     string     `json:"type"` // input_text | input_image | input_file | output_text
	Text     string     `json:"text,omitempty"`
	ImageURL string     `json:"image_url,omitempty"` // MUST be data:<mime>;base64,... (never raw URL)
	Detail   string     `json:"detail,omitempty"`
	Filename string     `json:"filename,omitempty"`
	FileData string     `json:"file_data,omitempty"` // MUST be data:<mime>;base64,... (never raw URL)
	AssetID  *uuid.UUID `json:"asset_id,omitempty"`  // Internal storage reference hydrated to Base64 in Step 1
	MimeType string     `json:"mime_type,omitempty"`
}

// SummaryText captures a reasoning summary element returned by OpenAI Responses API.
type SummaryText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// LLMInputItem represents one chronological item in the OpenAI Responses API input/output sequence.
type LLMInputItem struct {
	Type             string        `json:"type"` // message | reasoning | function_call | function_call_output
	ID               string        `json:"id,omitempty"`
	Role             string        `json:"role,omitempty"` // user | assistant
	Content          []ContentPart `json:"content,omitempty"`
	Summary          []SummaryText `json:"summary,omitempty"`
	EncryptedContent string        `json:"encrypted_content,omitempty"` // ALWAYS persisted & replayed verbatim across model switches
	CallID           string        `json:"call_id,omitempty"`
	Name             string        `json:"name,omitempty"`
	Arguments        string        `json:"arguments,omitempty"`
	Output           string        `json:"output,omitempty"`
}

// ToolRisk classifies whether a tool can execute immediately or must pass through the Review Agent.
type ToolRisk string

const (
	RiskSafe           ToolRisk = "safe"
	RiskReviewRequired ToolRisk = "review_required"
)

// ToolSpec defines a function tool schema exposed to OpenAI Responses API.
type ToolSpec struct {
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	Parameters    json.RawMessage `json:"parameters"`
	Risk          ToolRisk        `json:"risk"`
	Source        string          `json:"source,omitempty"` // builtin | tavily | mcp
	ProgramAccess ProgramAccess   `json:"-"`
}

type ProgramAccess string

const (
	ProgramRead   ProgramAccess = "read"
	ProgramSerial ProgramAccess = "serial"
)

type PTCMode string

const (
	PTCOff   PTCMode = "off"
	PTCMixed PTCMode = "mixed"
	PTCOnly  PTCMode = "only"
)

// LLMRequest is the canonical outbound request to POST /v1/responses (HTTP POST + SSE only).
type LLMRequest struct {
	Model             string
	Instructions      string
	Input             []LLMInputItem
	Tools             []ToolSpec
	MaxOutputTokens   int
	ReasoningEffort   domain.ReasoningEffort
	PromptCacheKey    string
	ParallelToolCalls bool
	// Optional audit correlation metadata (never sent to OpenAI upstream).
	AuditUserID      string
	AuditAssistantID string
	AuditRunID       string
	AuditStepNo      int

	// Billing metadata. Billable=true only for the user-visible main loop;
	// compact/reviewer/curator/summary are platform-funded.
	BillingSource string
	Billable      bool
}

// LLMUsage records provider-reported token counts used for 80% compact thresholding and cache diagnostics.
type LLMUsage struct {
	InputTokens     int `json:"input_tokens"`
	CachedTokens    int `json:"cached_tokens"`
	OutputTokens    int `json:"output_tokens"`
	ReasoningTokens int `json:"reasoning_tokens"`
}

// LLMResponse aggregates completed output items and token usage from one Responses API SSE stream.
type LLMResponse struct {
	ID          string
	OutputItems []LLMInputItem
	Usage       LLMUsage
}

const (
	ScheduleKindExplicit      = "schedule"
	ScheduleKindProactiveChat = "proactive_chat"
	ScheduleKindProactiveNews = "proactive_news"
	ScheduleKindWebhook       = "webhook"
)

// DueScheduleEvent carries a triggered Temporal Schedule, proactive friend wakeup, or inbound webhook into Step 2's <system-reminder>.
type DueScheduleEvent struct {
	ScheduleID    uuid.UUID `json:"schedule_id"`
	Name          string    `json:"name"`
	PromptPayload string    `json:"prompt_payload"`
	TriggeredAt   time.Time `json:"triggered_at"`
	Kind          string    `json:"kind,omitempty"` // "" | "schedule" | "proactive_chat" | "proactive_news" | "webhook"
}

// StepInbox holds runtime signals queued before or during the previous loop step.
type StepInbox struct {
	NewUserMsgSeqs []int64            `json:"new_user_msg_seqs,omitempty"`
	DueSchedules   []DueScheduleEvent `json:"due_schedules,omitempty"`
}

// IsEmpty reports whether there are no queued messages or due schedules.
func (in StepInbox) IsEmpty() bool {
	return len(in.NewUserMsgSeqs) == 0 && len(in.DueSchedules) == 0
}

// Run records one durable agent execution cycle in agent_runs.
type Run struct {
	ID               uuid.UUID       `json:"id"`
	UserID           uuid.UUID       `json:"user_id"`
	AssistantID      uuid.UUID       `json:"assistant_id"`
	WorkflowID       string          `json:"workflow_id"`
	TriggerType      string          `json:"trigger_type"` // user_message | schedule
	Status           string          `json:"status"`       // running | completed | force_stopped | failed | cancelled
	TotalSteps       int             `json:"total_steps"`
	SoftWarnedAt     *int            `json:"soft_warned_at,omitempty"`
	LastInputTokens  int             `json:"last_input_tokens"`
	LastCachedTokens int             `json:"last_cached_tokens"`
	LastOutputTokens int             `json:"last_output_tokens"`
	ErrorInfo        json.RawMessage `json:"error_info,omitempty"`
	StartedAt        time.Time       `json:"started_at"`
	FinishedAt       *time.Time      `json:"finished_at,omitempty"`
}

// SystemReminderRecord is a first-class persisted row in system_reminders.
type SystemReminderRecord struct {
	ID              uuid.UUID   `json:"id"`
	UserID          uuid.UUID   `json:"user_id"`
	AssistantID     uuid.UUID   `json:"assistant_id"`
	RunID           *uuid.UUID  `json:"run_id,omitempty"`
	Epoch           int         `json:"epoch"`
	StepNo          int         `json:"step_no"`
	TriggerKinds    []string    `json:"trigger_kinds"`
	CoreRevFrom     *int64      `json:"core_rev_from,omitempty"`
	CoreRevTo       *int64      `json:"core_rev_to,omitempty"`
	ScheduleIDs     []uuid.UUID `json:"schedule_ids"`
	UserMsgSeqs     []int64     `json:"user_msg_seqs"`
	RenderedContent string      `json:"rendered_content"`
	CreatedAt       time.Time   `json:"created_at"`
}

// ToolCallRecord is a first-class persisted row in tool_calls.
type ToolCallRecord struct {
	ID               uuid.UUID         `json:"id"`
	UserID           uuid.UUID         `json:"user_id"`
	AssistantID      uuid.UUID         `json:"assistant_id"`
	RunID            *uuid.UUID        `json:"run_id,omitempty"`
	Epoch            int               `json:"epoch"`
	StepNo           int               `json:"step_no"`
	ProviderCallID   string            `json:"provider_call_id"`
	ParentToolCallID *uuid.UUID        `json:"parent_tool_call_id,omitempty"`
	ProgramCallIndex *uint32           `json:"program_call_index,omitempty"`
	ToolName         string            `json:"tool_name"`
	Arguments        json.RawMessage   `json:"arguments"`
	Status           string            `json:"status"`          // running | succeeded | failed | blocked_by_reviewer | outcome_unknown
	ReviewDecision   string            `json:"review_decision"` // skipped | allow | deny
	ReviewReason     string            `json:"review_reason"`
	OutputContent    string            `json:"output_content"`
	SentMessageID    *uuid.UUID        `json:"sent_message_id,omitempty"`
	DurationMS       int               `json:"duration_ms"`
	StartedAt        time.Time         `json:"started_at"`
	FinishedAt       *time.Time        `json:"finished_at,omitempty"`
	InspectAssets    []InspectAssetRef `json:"-"`
}

// ContextItem is one persisted chronological entry in context_items for deterministic L0 replay.
type ContextItem struct {
	ID              int64           `json:"id"`
	UserID          uuid.UUID       `json:"user_id"`
	AssistantID     uuid.UUID       `json:"assistant_id"`
	RunID           *uuid.UUID      `json:"run_id,omitempty"`
	Epoch           int             `json:"epoch"`
	StepNo          int             `json:"step_no"`
	ItemType        string          `json:"item_type"` // user_message | system_reminder | reasoning | assistant_message | function_call | function_call_output
	ModelName       string          `json:"model_name"`
	RefMessageID    *uuid.UUID      `json:"ref_message_id,omitempty"`
	RefReminderID   *uuid.UUID      `json:"ref_reminder_id,omitempty"`
	RefToolCallID   *uuid.UUID      `json:"ref_tool_call_id,omitempty"`
	Payload         json.RawMessage `json:"payload"`
	SearchText      string          `json:"search_text"`
	CoreRevInjected *int64          `json:"core_rev_injected,omitempty"`
	TokenCount      int             `json:"token_count"`
	CreatedAt       time.Time       `json:"created_at"`
}

// ContextCheckpoint stores a self-sent Compact snapshot for an epoch.
type ContextCheckpoint struct {
	ID                   int64     `json:"id"`
	UserID               uuid.UUID `json:"user_id"`
	AssistantID          uuid.UUID `json:"assistant_id"`
	Epoch                int       `json:"epoch"`
	SummaryText          string    `json:"summary_text"`
	CoreBaselineSnapshot string    `json:"core_baseline_snapshot"`
	BaselineCoreRev      int64     `json:"baseline_core_rev"`
	CoversUntilItemID    int64     `json:"covers_until_item_id"`
	CoversUntilSeq       int64     `json:"covers_until_seq"`
	TokenCount           int       `json:"token_count"`
	CreatedAt            time.Time `json:"created_at"`
}

// ContextStatus summarizes current epoch usage relative to the 80% compact threshold.
type ContextStatus struct {
	AssistantID         uuid.UUID          `json:"assistant_id"`
	CurrentEpoch        int                `json:"current_epoch"`
	MaxInputTokens      int                `json:"max_input_tokens"`
	CompactThreshold    int                `json:"compact_threshold"`
	EstimatedTokens     int                `json:"estimated_tokens"`
	UsageRatio          float64            `json:"usage_ratio"`
	ItemCount           int                `json:"item_count"`
	LastInputTokens     int                `json:"last_input_tokens"`
	LastCachedTokens    int                `json:"last_cached_tokens"`
	PromptCacheHitRatio float64            `json:"prompt_cache_hit_ratio"`
	LatestCheckpoint    *ContextCheckpoint `json:"latest_checkpoint,omitempty"`
}

// RunTrace returns the complete auditable trace for one agent run.
type RunTrace struct {
	Run       Run                    `json:"run"`
	Reminders []SystemReminderRecord `json:"system_reminders"`
	ToolCalls []ToolCallRecord       `json:"tool_calls"`
}

// AdminOverview aggregates platform-wide operational stats for frontend/admin.
type AdminOverview struct {
	TotalUsers           int64   `json:"total_users"`
	ActiveUsers          int64   `json:"active_users"`
	TotalBalanceUSDMicros int64   `json:"total_balance_usd_micros"`
	FrozenCreditAccounts int64   `json:"frozen_credit_accounts"`
	TotalAssistants      int64   `json:"total_assistants"`
	RunningLoops         int64   `json:"running_loops"`
	ForceStoppedRuns     int64   `json:"force_stopped_runs"`
	ReviewedDeniedTools  int64   `json:"reviewed_denied_tools"`
	AvgCacheHitRatio     float64 `json:"avg_cache_hit_ratio"`
}

// ReviewRequest is passed to the Review Agent for high-risk tool invocations.
type ReviewRequest struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	RecentGoal  string
	ToolName    string
	Arguments   string
}

// ReviewDecision is returned by the Review Agent.
type ReviewDecision struct {
	Allow  bool   `json:"allow"`
	Reason string `json:"reason"`
}
