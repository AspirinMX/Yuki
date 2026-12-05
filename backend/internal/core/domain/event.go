package domain

import (
	"time"

	"github.com/google/uuid"
)

// Client WebSocket event types (server -> client).
const (
	EventMessageCreated       = "message.created"
	EventRunStarted           = "run.started"
	EventRunStepStarted       = "run.step_started"
	EventRunCompacted         = "run.compacted"
	EventRunCompleted         = "run.completed"
	EventRunForceStopped      = "run.force_stopped"
	EventRunFailed            = "run.failed"
	EventRunCancelled         = "run.cancelled"
	EventRunToolStarted       = "run.tool.started"
	EventRunToolReviewed      = "run.tool.reviewed"
	EventRunToolFinished      = "run.tool.finished"
	EventWorkingMemoryChanged = "working_memory.changed"
	EventAssistantStatus      = "assistant.status"
	EventAssistantUnread      = "assistant.unread_updated"
	EventAssistantDeleted     = "assistant.deleted"
)

// AssistantStatus represents ephemeral execution states surfaced to Telegram-like clients.
type AssistantStatus string

const (
	StatusIdle        AssistantStatus = "idle"
	StatusTyping      AssistantStatus = "typing"
	StatusRunningTool AssistantStatus = "running_tool"
	StatusCompacting  AssistantStatus = "compacting"
)

// Event is the canonical envelope broadcast over Redis Pub/Sub and Client WebSocket.
type Event struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"`
	TS          time.Time `json:"ts"`
	UserID      uuid.UUID `json:"-"`
	AssistantID uuid.UUID `json:"assistant_id,omitempty"`
	Data        any       `json:"data"`
}
