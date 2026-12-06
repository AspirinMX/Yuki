package chat

import (
	"context"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
)

// MediaReader resolves finalized user-owned attachments for the timeline.
type MediaReader interface {
	GetUploadedAsset(ctx context.Context, userID, assetID uuid.UUID) (media.Asset, error)
}

// Repository abstracts PostgreSQL persistence for assistants, templates, messages, and schedules.
type Repository interface {
	// Assistants
	CreateAssistant(ctx context.Context, a Assistant) (Assistant, error)
	GetAssistant(ctx context.Context, userID, assistantID uuid.UUID) (Assistant, error)
	ListAssistants(ctx context.Context, userID uuid.UUID, includeArchived bool) ([]Assistant, error)
	UpdateAssistant(ctx context.Context, a Assistant) (Assistant, error)
	DeleteAssistant(ctx context.Context, userID, assistantID uuid.UUID) error
	IncrementEpoch(ctx context.Context, userID, assistantID uuid.UUID) (int, error)

	// Templates
	CreateTemplate(ctx context.Context, tpl AssistantTemplate) (AssistantTemplate, error)
	GetTemplate(ctx context.Context, id uuid.UUID) (AssistantTemplate, error)
	ListTemplates(ctx context.Context) ([]AssistantTemplate, error)
	UpdateTemplate(ctx context.Context, tpl AssistantTemplate) (AssistantTemplate, error)
	DeleteTemplate(ctx context.Context, id uuid.UUID) error

	// Timeline Messages (atomic seq allocation + idempotency)
	AppendMessage(ctx context.Context, msg Message) (Message, bool, error) // bool: alreadyExisted via client_msg_id
	ListMessages(ctx context.Context, userID, assistantID uuid.UUID, beforeSeq, afterSeq *int64, limit int) ([]Message, error)
	ListMessagesRange(ctx context.Context, userID, assistantID uuid.UUID, fromSeq, toSeq int64, limit int) ([]Message, error)
	ListPendingUserMessages(ctx context.Context, userID, assistantID uuid.UUID, seqs []int64) ([]Message, error)
	GetLatestMessagesByAssistants(ctx context.Context, userID uuid.UUID, assistantIDs []uuid.UUID) (map[uuid.UUID]Message, error)
	MarkRead(ctx context.Context, userID, assistantID uuid.UUID, lastReadSeq int64) (int64, int64, error) // returns (newLastReadSeq, unreadCount)
	CountUnread(ctx context.Context, userID, assistantID uuid.UUID) (int64, error)

	// Schedules
	CreateSchedule(ctx context.Context, sched AssistantSchedule) (AssistantSchedule, error)
	GetSchedule(ctx context.Context, userID, scheduleID uuid.UUID) (AssistantSchedule, error)
	ListSchedules(ctx context.Context, userID, assistantID uuid.UUID) ([]AssistantSchedule, error)
	ListUserSchedules(ctx context.Context, userID uuid.UUID) ([]AssistantSchedule, error)
	UpdateSchedule(ctx context.Context, sched AssistantSchedule) (AssistantSchedule, error)
	DeleteSchedule(ctx context.Context, userID, scheduleID uuid.UUID) error
	WithActiveSchedule(ctx context.Context, userID, scheduleID uuid.UUID, fn func(AssistantSchedule) error) error
	MarkScheduleTriggered(ctx context.Context, scheduleID uuid.UUID) error
}

// EventPublisher broadcasts real-time events to Redis Pub/Sub -> Client WebSockets.
type EventPublisher interface {
	PublishEvent(ctx context.Context, evt domain.Event) error
}

// StatusReader reads ephemeral assistant runtime statuses from Redis.
type StatusReader interface {
	GetAssistantStatus(ctx context.Context, assistantID uuid.UUID) domain.AssistantStatus
	GetAssistantStatuses(ctx context.Context, assistantIDs []uuid.UUID) map[uuid.UUID]domain.AssistantStatus
}

// LoopDispatcher signals the Temporal durable AssistantLoopWorkflow for an assistant.
type LoopDispatcher interface {
	SignalUserMessage(ctx context.Context, userID, assistantID uuid.UUID, msgSeq int64, coalesceMS int) error
	SignalCancel(ctx context.Context, userID, assistantID uuid.UUID, runID *uuid.UUID) error
}

// ScheduleManager synchronizes assistant_schedules with Temporal Schedules.
type ScheduleManager interface {
	UpsertTemporalSchedule(ctx context.Context, sched AssistantSchedule) error
}

// WorkingMemoryInitializer seeds default working memory sections when an assistant is created.
type WorkingMemoryInitializer interface {
	InitDefaultSections(ctx context.Context, userID, assistantID uuid.UUID) error
}
