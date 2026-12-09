package chat

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

const DeactivationWorkflowName = "ResourceDeactivationWorkflow"

type Deactivation struct {
	Kind       string
	ResourceID uuid.UUID
	UserID     uuid.UUID
	ExternalID string
}

type DeactivationQueue interface {
	PendingDeactivations(ctx context.Context, limit int) ([]Deactivation, error)
	FinishDeactivationAttempt(ctx context.Context, job Deactivation, done bool) error
}

type DeactivationDispatcher interface {
	PauseTemporalSchedule(ctx context.Context, externalID string) error
	StopAssistantLoop(ctx context.Context, userID, assistantID uuid.UUID) error
}

type SandboxDeactivator interface {
	PauseDeletedAssistantSandbox(ctx context.Context, userID, assistantID uuid.UUID) error
}

type DeactivationService struct {
	queue      DeactivationQueue
	dispatcher DeactivationDispatcher
	sandbox    SandboxDeactivator
}

func NewDeactivationService(queue DeactivationQueue, dispatcher DeactivationDispatcher, sandbox SandboxDeactivator) *DeactivationService {
	return &DeactivationService{queue: queue, dispatcher: dispatcher, sandbox: sandbox}
}

func (s *DeactivationService) SweepDeactivations(ctx context.Context) error {
	pending, err := s.queue.PendingDeactivations(ctx, 50)
	if err != nil {
		return err
	}
	var failures []error
	for _, job := range pending {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		attempt, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := s.deactivate(attempt, job)
		cancel()
		if err != nil {
			failures = append(failures, fmt.Errorf("deactivate %s %s: %w", job.Kind, job.ResourceID, err))
		}
		if err := s.queue.FinishDeactivationAttempt(ctx, job, err == nil); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *DeactivationService) deactivate(ctx context.Context, job Deactivation) error {
	switch job.Kind {
	case "schedule":
		return s.dispatcher.PauseTemporalSchedule(ctx, job.ExternalID)
	case "assistant":
		stopErr := s.dispatcher.StopAssistantLoop(ctx, job.UserID, job.ResourceID)
		var pauseErr error
		if s.sandbox != nil {
			pauseErr = s.sandbox.PauseDeletedAssistantSandbox(ctx, job.UserID, job.ResourceID)
		}
		return errors.Join(stopErr, pauseErr)
	default:
		return fmt.Errorf("unknown deactivation kind %q", job.Kind)
	}
}
