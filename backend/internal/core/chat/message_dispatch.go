package chat

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

type MessageDispatch struct {
	MessageID   uuid.UUID
	UserID      uuid.UUID
	AssistantID uuid.UUID
	Seq         int64
	CoalesceMS  int
}

type MessageDispatchQueue interface {
	ClaimMessageDispatch(ctx context.Context) (*MessageDispatch, error)
	CompleteMessageDispatch(ctx context.Context, messageID uuid.UUID) error
}

type MessageSignaler interface {
	SignalUserMessage(ctx context.Context, userID, assistantID uuid.UUID, seq int64, coalesceMS int) error
}

// DispatchNextMessage claims a pending notification and acknowledges it after Temporal accepts it.
func DispatchNextMessage(ctx context.Context, queue MessageDispatchQueue, signaler MessageSignaler) (bool, error) {
	job, err := queue.ClaimMessageDispatch(ctx)
	if err != nil || job == nil {
		return false, err
	}
	if err := signaler.SignalUserMessage(ctx, job.UserID, job.AssistantID, job.Seq, job.CoalesceMS); err != nil {
		return true, fmt.Errorf("wake assistant for message %s: %w", job.MessageID, err)
	}
	return true, queue.CompleteMessageDispatch(ctx, job.MessageID)
}
