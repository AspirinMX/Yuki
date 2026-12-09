package temporal

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/credit"
	"github.com/AspirinMX/yuki/internal/core/desktop"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/proactive"
)

// LoopSignaler sends signals from ScheduleTriggerWorkflow into AssistantLoopWorkflow.
type LoopSignaler interface {
	SignalScheduleDue(ctx context.Context, userID, assistantID uuid.UUID, evt agent.DueScheduleEvent) error
}

// MemoryCurator runs asynchronous Core Memory curation after a turn completes.
type MemoryCurator interface {
	CurateAfterRun(ctx context.Context, userID, assistantID, runID uuid.UUID) error
}

// ProactiveRunner runs one cluster-wide proactive friend chat & NewsNow interest share scan tick.
type ProactiveRunner interface {
	RunTick(ctx context.Context) (proactive.DispatchStats, error)
}

// Activities hosts thin Temporal Activity wrappers around core/agent and core/proactive services.
type Activities struct {
	Engine         *agent.Engine
	Curator        MemoryCurator
	Signaler       LoopSignaler
	Proactive      ProactiveRunner
	Desktop        *desktop.Service
	Credit         *credit.Service
	Uploads        interface{ SweepExpiredUploads(context.Context) error }
	Deactivations  interface{ SweepDeactivations(context.Context) error }
	ScheduleSource interface {
		WithActiveSchedule(context.Context, uuid.UUID, uuid.UUID, func(chat.AssistantSchedule) error) error
	}
}

type StartRunActivityInput struct {
	UserID      uuid.UUID `json:"user_id"`
	AssistantID uuid.UUID `json:"assistant_id"`
	WorkflowID  string    `json:"workflow_id"`
	TriggerType string    `json:"trigger_type"`
}

func (a *Activities) StartRunActivity(ctx context.Context, in StartRunActivityInput) (agent.Run, error) {
	return a.Engine.StartRun(ctx, in.UserID, in.AssistantID, in.WorkflowID, in.TriggerType)
}

func (a *Activities) SweepDesktopsActivity(ctx context.Context) error {
	if a.Desktop == nil || a.Credit == nil {
		return nil
	}
	// E2B auto-pauses without a webhook. Reconcile open segments first so the
	// billing sweep does not charge time after an auto-pause.
	if segments, err := a.Credit.ListOpenSandboxSegments(ctx, 25); err == nil {
		for _, seg := range segments {
			inst, statusErr := a.Desktop.GetStatus(ctx, seg.UserID, seg.AssistantID)
			if statusErr == nil && inst.Status == desktop.StatusPaused {
				_ = a.Credit.CloseSandboxUsage(ctx, seg.SandboxID, time.Now().UTC())
			}
		}
	}
	_, _, err := a.Credit.SweepSandbox(ctx, 25, func(ctx context.Context, userID, assistantID uuid.UUID) error {
		_, pauseErr := a.Desktop.Pause(ctx, userID, assistantID)
		return pauseErr
	})
	return err
}

func (a *Activities) SweepMediaUploadsActivity(ctx context.Context) error {
	return a.Uploads.SweepExpiredUploads(ctx)
}

func (a *Activities) SweepDeactivationsActivity(ctx context.Context) error {
	return a.Deactivations.SweepDeactivations(ctx)
}

func (a *Activities) ExecuteStepActivity(ctx context.Context, in agent.StepInput) (agent.StepResult, error) {
	beat := func() {
		activity.RecordHeartbeat(ctx, map[string]any{
			"run_id":  in.RunID.String(),
			"step_no": in.StepNo,
			"ts":      time.Now().UTC(),
		})
	}
	beat()
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				beat()
			}
		}
	}()
	return a.Engine.ExecuteStep(ctx, in, beat)
}

type FinishRunActivityInput struct {
	UserID      uuid.UUID `json:"user_id"`
	AssistantID uuid.UUID `json:"assistant_id"`
	RunID       uuid.UUID `json:"run_id"`
	Status      string    `json:"status"`
	ErrorMsg    string    `json:"error_msg"`
}

func (a *Activities) FinishRunActivity(ctx context.Context, in FinishRunActivityInput) error {
	return a.Engine.FinishRun(ctx, in.UserID, in.AssistantID, in.RunID, in.Status, in.ErrorMsg)
}

type CurateCoreMemoryInput struct {
	UserID      uuid.UUID `json:"user_id"`
	AssistantID uuid.UUID `json:"assistant_id"`
	RunID       uuid.UUID `json:"run_id"`
}

func (a *Activities) CurateCoreMemoryActivity(ctx context.Context, in CurateCoreMemoryInput) error {
	if a.Curator == nil {
		return nil
	}
	return a.Curator.CurateAfterRun(ctx, in.UserID, in.AssistantID, in.RunID)
}

func (a *Activities) SignalScheduleDueActivity(ctx context.Context, in ScheduleTriggerInput) error {
	if a.Signaler == nil {
		return nil
	}
	err := a.ScheduleSource.WithActiveSchedule(ctx, in.UserID, in.ScheduleID, func(schedule chat.AssistantSchedule) error {
		if !schedule.Enabled || schedule.AssistantID != in.AssistantID {
			return nil
		}
		return a.Signaler.SignalScheduleDue(ctx, schedule.UserID, schedule.AssistantID, agent.DueScheduleEvent{
			ScheduleID: schedule.ID, Name: schedule.Name, PromptPayload: schedule.PromptPayload, TriggeredAt: time.Now().UTC(),
		})
	})
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	return err
}

func (a *Activities) RunProactiveTickActivity(ctx context.Context) (proactive.DispatchStats, error) {
	if a.Proactive == nil {
		return proactive.DispatchStats{}, nil
	}
	return a.Proactive.RunTick(ctx)
}
