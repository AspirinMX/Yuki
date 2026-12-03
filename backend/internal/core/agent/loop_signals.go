package agent

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Durable loop workflow and signal identifiers shared between delivery/temporal and adapter/temporal
// without introducing any dependency between delivery and adapter.
const (
	AssistantLoopWorkflowName   = "AssistantLoopWorkflow"
	ScheduleTriggerWorkflowName = "ScheduleTriggerWorkflow"
	ProactiveTickWorkflowName   = "ProactiveTickWorkflow"
	ProactiveTickScheduleID     = "yuki-proactive-tick"

	SigUserMessage = "user_message"
	SigScheduleDue = "schedule_due"
	SigCancel      = "cancel_run"
)

// WorkflowIDForAssistant returns the canonical durable loop ID for one assistant.
func WorkflowIDForAssistant(userID, assistantID uuid.UUID) string {
	return fmt.Sprintf("assistant-loop:%s:%s", userID.String(), assistantID.String())
}

// UserMessageSignal notifies the assistant loop of a newly persisted user message seq.
type UserMessageSignal struct {
	MessageSeq int64 `json:"message_seq"`
	CoalesceMS int   `json:"coalesce_ms"`
}

// ScheduleDueSignal notifies the assistant loop that a scheduled task is due.
type ScheduleDueSignal struct {
	Event DueScheduleEvent `json:"event"`
}

// CancelSignal requests cancellation of the active agent run.
type CancelSignal struct {
	RunID *uuid.UUID `json:"run_id,omitempty"`
}

// LoopWorkflowInput holds initial and ContinueAsNew carried state for AssistantLoopWorkflow.
type LoopWorkflowInput struct {
	UserID       uuid.UUID     `json:"user_id"`
	AssistantID  uuid.UUID     `json:"assistant_id"`
	IdleTimeout  time.Duration `json:"idle_timeout"`
	ActiveRunID  *uuid.UUID    `json:"active_run_id,omitempty"`
	StepNo       int           `json:"step_no,omitempty"`
	SoftWarnedAt *int          `json:"soft_warned_at,omitempty"`
	PendingInbox StepInbox     `json:"pending_inbox,omitempty"`
	CoalesceMS   int           `json:"coalesce_ms,omitempty"`
}

// ScheduleTriggerInput is invoked by Temporal Schedules to forward a due trigger into AssistantLoopWorkflow.
type ScheduleTriggerInput struct {
	UserID        uuid.UUID `json:"user_id"`
	AssistantID   uuid.UUID `json:"assistant_id"`
	ScheduleID    uuid.UUID `json:"schedule_id"`
	Name          string    `json:"name"`
	PromptPayload string    `json:"prompt_payload"`
}
