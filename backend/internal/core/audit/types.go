package audit

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	CategoryControlPlane  = "control_plane"
	CategoryLLMRawRequest = "llm_raw_request"
	CategoryToolCallAVC   = "tool_call_avc"
	CategorySandboxCall   = "sandbox_call"
	CategoryXrayEgress    = "xray_egress"
	CategorySELinuxAVC    = "selinux_avc"

	SeverityInfo     = "info"
	SeverityWarn     = "warn"
	SeverityHigh     = "high"
	SeverityCritical = "critical"

	OutcomeSuccess = "success"
	OutcomeDenied  = "denied"
	OutcomeFailure = "failure"

	ActorUser    = "user"
	ActorAdmin   = "admin"
	ActorAgent   = "agent"
	ActorSandbox = "sandbox"
	ActorSystem  = "system"

	DefaultAuditTopic      = "yuki.audit.events.v1"
	DefaultRiskPolicyTopic = "yuki.risk.policy.v1"
)

// Event is the canonical audit & security telemetry envelope persisted in PG audit_events
// (for low-frequency control-plane events) and streamed via Outbox -> Debezium -> Kafka
// into ClickHouse + RustFS cold archive (for all categories).
type Event struct {
	Seq          int64           `json:"seq,omitempty"`
	ID           uuid.UUID       `json:"event_id"`
	Timestamp    time.Time       `json:"ts"`
	Category     string          `json:"category"`
	Action       string          `json:"action"`
	Severity     string          `json:"severity"`
	Outcome      string          `json:"outcome"`
	ActorType    string          `json:"actor_type"`
	ActorID      string          `json:"actor_id"`
	TargetUserID string          `json:"target_user_id,omitempty"`
	AssistantID  string          `json:"assistant_id,omitempty"`
	RunID        string          `json:"run_id,omitempty"`
	SandboxID    string          `json:"sandbox_id,omitempty"`
	ResourceType string          `json:"resource_type,omitempty"`
	ResourceID   string          `json:"resource_id,omitempty"`
	RequestID    string          `json:"request_id,omitempty"`
	TraceID      string          `json:"trace_id,omitempty"`
	IP           string          `json:"ip,omitempty"`
	UserAgent    string          `json:"user_agent,omitempty"`
	PayloadRef   string          `json:"payload_ref,omitempty"`
	PayloadSHA   string          `json:"payload_sha256,omitempty"`
	PayloadBytes int64           `json:"payload_bytes,omitempty"`
	Metadata     json.RawMessage `json:"metadata,omitempty"`
	PrevHash     string          `json:"prev_hash,omitempty"`
	EventHash    string          `json:"event_hash,omitempty"`
}

// LLMRawAuditMeta captures structured metadata for ClickHouse yuki_audit.llm_request_logs
// while the Base64-stripped raw request/response JSON lives compressed in RustFS (Claim-Check).
type LLMRawAuditMeta struct {
	UserID          string `json:"user_id"`
	AssistantID     string `json:"assistant_id"`
	RunID           string `json:"run_id"`
	StepNo          int    `json:"step_no"`
	Model           string `json:"model"`
	ReasoningEffort string `json:"reasoning_effort"`
	PromptCacheKey  string `json:"prompt_cache_key"`
	StatusCode      int    `json:"status_code"`
	LatencyMS       int64  `json:"latency_ms"`
	InputTokens     int    `json:"input_tokens"`
	CachedTokens    int    `json:"cached_tokens"`
	OutputTokens    int    `json:"output_tokens"`
	ReasoningTokens int    `json:"reasoning_tokens"`
	RedactedBase64N int    `json:"redacted_base64_n"`
	ErrorMessage    string `json:"error_message,omitempty"`
}

// ListFilter filters low-frequency control-plane audit queries served directly from PostgreSQL.
type ListFilter struct {
	ActorID  string
	Action   string
	Severity string
	Outcome  string
	From     *time.Time
	To       *time.Time
	Limit    int
	Offset   int
}
