package proactive

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// NewsFetcher fetches trending headlines from the self-hosted NewsNow service (with shared cache).
type NewsFetcher interface {
	FetchSource(ctx context.Context, sourceID string) ([]NewsItem, error)
}

// UserDirectory lists active users and their candidate assistants / tail messages for zero-token gating.
type UserDirectory interface {
	ListActiveUsers(ctx context.Context, limit, offset int) ([]UserCandidate, error)
	ListUserAssistants(ctx context.Context, userID uuid.UUID) ([]AssistantCandidate, error)
	ListRecentMessages(ctx context.Context, userID, assistantID uuid.UUID, limit int) ([]RecentMessage, error)
}

// StateStore tracks per-user daily caps, cooldown timestamps, and already-shared news dedup keys (Redis).
type StateStore interface {
	GetDailyCount(ctx context.Context, userID uuid.UUID, localDay string) (int, error)
	IncrDailyCount(ctx context.Context, userID uuid.UUID, localDay string, ttl time.Duration) error
	GetLastTriggeredAt(ctx context.Context, userID uuid.UUID, kind Kind) (time.Time, bool, error)
	SetLastTriggeredAt(ctx context.Context, userID uuid.UUID, kind Kind, at time.Time, ttl time.Duration) error
	FilterUnseenNewsKeys(ctx context.Context, userID uuid.UUID, keys []string) (map[string]bool, error)
	MarkNewsKeysSeen(ctx context.Context, userID uuid.UUID, keys []string, ttl time.Duration) error
}

// LoopSignaler dispatches a proactive wakeup signal into the chosen assistant's durable loop.
type LoopSignaler interface {
	SignalProactive(ctx context.Context, userID, assistantID uuid.UUID, evt ProactiveEvent) error
}
