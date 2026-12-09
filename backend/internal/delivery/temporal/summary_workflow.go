package temporal

import (
	"context"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/AspirinMX/yuki/internal/core/memory/summary"
)

// SummaryRunner executes one epoch summary generation inside an activity.
type SummaryRunner interface {
	RunEpoch(ctx context.Context, userID, assistantID uuid.UUID, epoch int) error
}

type SummaryActivities struct {
	Runner SummaryRunner
}

func (a *SummaryActivities) RunEpochSummaryActivity(ctx context.Context, in summary.WorkflowInput) error {
	if a == nil || a.Runner == nil {
		return nil
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				activity.RecordHeartbeat(ctx, map[string]any{"epoch": in.Epoch, "assistant_id": in.AssistantID.String()})
			}
		}
	}()
	return a.Runner.RunEpoch(ctx, in.UserID, in.AssistantID, in.Epoch)
}

// EpochSummaryWorkflow is a thin durable shell around one summary activity.
func EpochSummaryWorkflow(ctx workflow.Context, in summary.WorkflowInput) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 30 * time.Minute,
		HeartbeatTimeout:    2 * time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    10 * time.Second,
			BackoffCoefficient: 2.0,
			MaximumAttempts:    3,
		},
	})
	var acts *SummaryActivities
	return workflow.ExecuteActivity(ctx, acts.RunEpochSummaryActivity, in).Get(ctx, nil)
}

// RegisterSummary registers the summary workflow and activity on a dedicated worker.
func RegisterSummary(w worker.Worker, acts *SummaryActivities) {
	w.RegisterWorkflowWithOptions(EpochSummaryWorkflow, workflow.RegisterOptions{Name: summary.WorkflowName})
	w.RegisterActivity(acts.RunEpochSummaryActivity)
}
