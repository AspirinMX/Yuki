package temporal

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	"github.com/AspirinMX/yuki/internal/core/memory/summary"
)

// SummaryStarter starts the independent L3 epoch summary workflow on its own
// Temporal task queue. PostgreSQL only stores summary state and coverage.
type SummaryStarter struct {
	client    *Client
	taskQueue string
}

func NewSummaryStarter(c *Client, taskQueue string) *SummaryStarter {
	return &SummaryStarter{client: c, taskQueue: taskQueue}
}

func (s *SummaryStarter) StartEpochSummary(ctx context.Context, userID, assistantID uuid.UUID, epoch int) error {
	if s == nil || s.client == nil || s.client.SDK == nil || epoch <= 0 {
		return nil
	}
	taskQueue := s.taskQueue
	if taskQueue == "" {
		taskQueue = "yuki-summary-queue"
	}
	_, err := s.client.SDK.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                    summary.WorkflowIDForEpoch(assistantID, epoch),
		TaskQueue:             taskQueue,
		WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_ALLOW_DUPLICATE_FAILED_ONLY,
	}, summary.WorkflowName, summary.WorkflowInput{UserID: userID, AssistantID: assistantID, Epoch: epoch})
	var alreadyStarted *serviceerror.WorkflowExecutionAlreadyStarted
	if errors.As(err, &alreadyStarted) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("start epoch summary workflow: %w", err)
	}
	return nil
}
