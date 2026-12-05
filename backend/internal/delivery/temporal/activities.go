package temporal

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/proactive"
)

// LoopSignaler sends signals from ScheduleTriggerWorkflow into AssistantLoopWorkflow.
type LoopSignaler interface {
	SignalScheduleDue(ctx context.Context, userID, assistantID uuid.UUID, evt agent.DueScheduleEvent) error
}

// MemoryCurator runs asynchronous working memory curation after a turn completes.
type MemoryCurator interface {
	CurateAfterRun(ctx context.Context, userID, assistantID, runID uuid.UUID) error
}

// ProactiveRunner runs one cluster-wide proactive friend chat & NewsNow interest share scan tick.
type ProactiveRunner interface {
	RunTick(ctx context.Context) (proactive.DispatchStats, error)
}

type SandboxMaintenance interface {
	CollectAVCDenials(ctx context.Context, limit int) error
	PauseIdleSandboxes(ctx context.Context, limit int) (int, error)
}

// Activities hosts thin Temporal Activity wrappers around core/agent and core/proactive services.
type Activities struct {
	Engine    *agent.Engine
	Curator   MemoryCurator
	Signaler  LoopSignaler
	Proactive ProactiveRunner
	Sandbox   SandboxMaintenance
	Uploads   interface{ SweepExpiredUploads(context.Context) error }
}

func (a *Activities) SweepSandboxesActivity(ctx context.Context) error {
	avcErr := a.Sandbox.CollectAVCDenials(ctx, 25)
	_, pauseErr := a.Sandbox.PauseIdleSandboxes(ctx, 25)
	return errors.Join(avcErr, pauseErr)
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

func (a *Activities) SweepMediaUploadsActivity(ctx context.Context) error {
	return a.Uploads.SweepExpiredUploads(ctx)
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

type CurateWorkingMemoryInput struct {
	UserID      uuid.UUID `json:"user_id"`
	AssistantID uuid.UUID `json:"assistant_id"`
	RunID       uuid.UUID `json:"run_id"`
}

func (a *Activities) CurateWorkingMemoryActivity(ctx context.Context, in CurateWorkingMemoryInput) error {
	if a.Curator == nil {
		return nil
	}
	return a.Curator.CurateAfterRun(ctx, in.UserID, in.AssistantID, in.RunID)
}

func (a *Activities) SignalScheduleDueActivity(ctx context.Context, in ScheduleTriggerInput) error {
	if a.Signaler == nil {
		return nil
	}
	return a.Signaler.SignalScheduleDue(ctx, in.UserID, in.AssistantID, agent.DueScheduleEvent{
		ScheduleID:    in.ScheduleID,
		Name:          in.Name,
		PromptPayload: in.PromptPayload,
		TriggeredAt:   time.Now().UTC(),
	})
}

func (a *Activities) RunProactiveTickActivity(ctx context.Context) (proactive.DispatchStats, error) {
	if a.Proactive == nil {
		return proactive.DispatchStats{}, nil
	}
	return a.Proactive.RunTick(ctx)
}
