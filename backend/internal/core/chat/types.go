package chat

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
)

const (
	RoleUser        = "user"
	RoleAssistant   = "assistant"
	RoleSystemEvent = "system_event"

	SenderUser        = "user"
	SenderSendMessage = "send_message_tool"
	SenderSystem      = "system"

	ScheduleTypeCron     = "cron"
	ScheduleTypeOnce     = "once"
	ScheduleTypeInterval = "interval"
)

// ModelConfig configures per-assistant LLM parameters adhering to platform invariants.
type ModelConfig struct {
	MaxInputTokens  int                    `json:"max_input_tokens"`
	MaxOutputTokens int                    `json:"max_output_tokens"`
	CompactRatio    float64                `json:"compact_ratio"`
	ReasoningEffort domain.ReasoningEffort `json:"reasoning_effort"`
	SoftStepWarn    int                    `json:"soft_step_warn"`
	HardStepGrace   int                    `json:"hard_step_grace"`
	CoalesceMS      int                    `json:"coalesce_ms"`
}

// DefaultModelConfig returns platform-compliant defaults for gpt-6.2-astra.
func DefaultModelConfig() ModelConfig {
	return ModelConfig{
		MaxInputTokens:  domain.AstraMaxInputTokens,
		MaxOutputTokens: domain.AstraMaxOutputTokens,
		CompactRatio:    domain.DefaultCompactRatio,
		ReasoningEffort: domain.ReasoningMedium,
		SoftStepWarn:    domain.DefaultSoftStepWarn,
		HardStepGrace:   domain.DefaultHardStepGrace,
		CoalesceMS:      domain.DefaultCoalesceMS,
	}
}

// NormalizeAndValidate fills missing defaults and validates all limits & reasoning enum.
func (c ModelConfig) NormalizeAndValidate() (ModelConfig, error) {
	def := DefaultModelConfig()
	if c.MaxInputTokens == 0 {
		c.MaxInputTokens = def.MaxInputTokens
	}
	if c.MaxOutputTokens == 0 {
		c.MaxOutputTokens = def.MaxOutputTokens
	}
	if c.CompactRatio == 0 {
		c.CompactRatio = def.CompactRatio
	}
	if c.ReasoningEffort == "" {
		c.ReasoningEffort = def.ReasoningEffort
	}
	if c.SoftStepWarn == 0 {
		c.SoftStepWarn = def.SoftStepWarn
	}
	if c.HardStepGrace == 0 {
		c.HardStepGrace = def.HardStepGrace
	}
	if c.CoalesceMS == 0 {
		c.CoalesceMS = def.CoalesceMS
	}
	if err := domain.ValidateModelLimits(c.MaxInputTokens, c.MaxOutputTokens, c.CompactRatio); err != nil {
		return ModelConfig{}, err
	}
	if err := c.ReasoningEffort.Validate(); err != nil {
		return ModelConfig{}, err
	}
	if c.SoftStepWarn <= 0 || c.HardStepGrace <= 0 || c.CoalesceMS < 0 {
		return ModelConfig{}, domain.ValidationError("invalid step or coalesce policy")
	}
	return c, nil
}

// ToolConfig controls which external/built-in tools are enabled for an assistant.
type ToolConfig struct {
	TavilyEnabled bool        `json:"tavily_enabled"`
	MCPIDs        []uuid.UUID `json:"mcp_ids"`
	ReviewPolicy  string      `json:"review_policy"` // default | strict
}

// Assistant is the top-level Telegram-style persistent contact entity.
type Assistant struct {
	ID            uuid.UUID              `json:"id"`
	UserID        uuid.UUID              `json:"user_id"`
	Name          string                 `json:"name"`
	AvatarAssetID *uuid.UUID             `json:"avatar_asset_id,omitempty"`
	Bio           string                 `json:"bio"`
	SystemPrompt  string                 `json:"system_prompt"`
	ModelName     string                 `json:"model_name"`
	ModelConfig   ModelConfig            `json:"model_config"`
	ToolConfig    ToolConfig             `json:"tool_config"`
	LastSeq       int64                  `json:"last_seq"`
	LastReadSeq   int64                  `json:"last_read_seq"`
	UnreadCount   int64                  `json:"unread_count"`
	CurrentEpoch  int                    `json:"current_epoch"`
	CoreMemoryRev int64                  `json:"core_memory_rev"`
	Pinned        bool                   `json:"pinned"`
	Archived      bool                   `json:"archived"`
	LastMessageAt *time.Time             `json:"last_message_at,omitempty"`
	Status        domain.AssistantStatus `json:"status,omitempty"`
	LastMessage   *Message               `json:"last_message,omitempty"`
	CreatedAt     time.Time              `json:"created_at"`
	UpdatedAt     time.Time              `json:"updated_at"`
}

// AssistantTemplate is an admin-curated preset starter assistant.
type AssistantTemplate struct {
	ID                 uuid.UUID   `json:"id"`
	Name               string      `json:"name"`
	AvatarURL          string      `json:"avatar_url"`
	Bio                string      `json:"bio"`
	SystemPrompt       string      `json:"system_prompt"`
	DefaultModelName   string      `json:"default_model_name"`
	DefaultModelConfig ModelConfig `json:"default_model_config"`
	DefaultToolConfig  ToolConfig  `json:"default_tool_config"`
	SortOrder          int         `json:"sort_order"`
	CreatedAt          time.Time   `json:"created_at"`
	UpdatedAt          time.Time   `json:"updated_at"`
}

// MessagePart represents one typed block inside an atomic timeline message bubble.
type MessagePart struct {
	Type     string          `json:"type"` // text | image | file | audio | web_sources | desktop_entry | context_boundary
	Text     string          `json:"text,omitempty"`
	AssetID  *uuid.UUID      `json:"asset_id,omitempty"`
	MimeType string          `json:"mime_type,omitempty"`
	Filename string          `json:"filename,omitempty"`
	Width    int             `json:"width,omitempty"`
	Height   int             `json:"height,omitempty"`
	Data     json.RawMessage `json:"data,omitempty"`
}

// Message is an atomic, completed timeline message (no streaming draft state).
type Message struct {
	ID          uuid.UUID       `json:"id"`
	UserID      uuid.UUID       `json:"user_id"`
	AssistantID uuid.UUID       `json:"assistant_id"`
	Seq         int64           `json:"seq"`
	ClientMsgID *string         `json:"client_msg_id,omitempty"`
	Role        string          `json:"role"`        // user | assistant | system_event
	SenderType  string          `json:"sender_type"` // user | send_message_tool | system
	RunID       *uuid.UUID      `json:"run_id,omitempty"`
	ToolCallID  *uuid.UUID      `json:"tool_call_id,omitempty"`
	ContentText string          `json:"content_text"`
	Parts       []MessagePart   `json:"parts"`
	ReplyToSeq  *int64          `json:"reply_to_seq,omitempty"`
	Metadata    json.RawMessage `json:"metadata,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// AssistantSchedule defines a cron, fixed-interval, or one-shot proactive trigger for an assistant.
type AssistantSchedule struct {
	ID                 uuid.UUID  `json:"id"`
	UserID             uuid.UUID  `json:"user_id"`
	AssistantID        uuid.UUID  `json:"assistant_id"`
	TemporalScheduleID string     `json:"temporal_schedule_id"`
	Name               string     `json:"name"`
	ScheduleType       string     `json:"schedule_type"` // cron | once | interval
	CronExpr           string     `json:"cron_expr,omitempty"`
	IntervalMinutes    *int       `json:"interval_minutes,omitempty"`
	RunAt              *time.Time `json:"run_at,omitempty"`
	Timezone           string     `json:"timezone"`
	PromptPayload      string     `json:"prompt_payload"`
	Enabled            bool       `json:"enabled"`
	LastTriggeredAt    *time.Time `json:"last_triggered_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// BootstrapPayload powers Telegram-style initial client load.
type BootstrapPayload struct {
	ServerTime time.Time   `json:"server_time"`
	Assistants []Assistant `json:"assistants"`
}

// AssistantDelta carries missed messages and read watermark for one assistant during reconnect sync.
type AssistantDelta struct {
	AssistantID uuid.UUID `json:"assistant_id"`
	LastSeq     int64     `json:"last_seq"`
	LastReadSeq int64     `json:"last_read_seq"`
	UnreadCount int64     `json:"unread_count"`
	Messages    []Message `json:"messages"`
}
