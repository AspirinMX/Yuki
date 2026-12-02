package temporal

import (
	"context"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"

	"github.com/AspirinMX/yuki/internal/core/agent"
)

// LoopSignaler sends signals from ScheduleTriggerWorkflow into AssistantLoopWorkflow.
type LoopSignaler interface {
	SignalScheduleDue(ctx context.Context, userID, assistantID uuid.UUID, evt agent.DueScheduleEvent) error
}

// MemoryCurator runs asynchronous working memory curation after a turn completes.
type MemoryCurator interface {
	CurateAfterRun(ctx context.Context, userID, assistantID, runID uuid.UUID) error
}

// Activities hosts thin Temporal Activity wrappers around core/agent services.
type Activities struct {
	Engine   *agent.Engine
	Curator  MemoryCurator
	Signaler LoopSignaler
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

func (a *Activities) ExecuteStepActivity(ctx context.Context, in agent.StepInput) (agent.StepResult, error) {
	return a.Engine.ExecuteStep(ctx, in, func() {
		activity.RecordHeartbeat(ctx, map[string]any{
			"run_id":  in.RunID.String(),
			"step_no": in.StepNo,
			"ts":      time.Now().UTC(),
		})
	})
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
