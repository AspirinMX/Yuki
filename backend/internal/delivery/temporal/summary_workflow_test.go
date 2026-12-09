package temporal_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/AspirinMX/yuki/internal/core/memory/summary"
	delivtemporal "github.com/AspirinMX/yuki/internal/delivery/temporal"
)

type summaryRunnerSpy struct {
	calls int
}

func (s *summaryRunnerSpy) RunEpoch(_ context.Context, _, _ uuid.UUID, _ int) error {
	s.calls++
	return nil
}

func TestEpochSummaryWorkflowRunsActivity(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	runner := &summaryRunnerSpy{}
	acts := &delivtemporal.SummaryActivities{Runner: runner}
	env.RegisterActivity(acts.RunEpochSummaryActivity)
	env.RegisterWorkflow(delivtemporal.EpochSummaryWorkflow)
	env.ExecuteWorkflow(delivtemporal.EpochSummaryWorkflow, summary.WorkflowInput{
		UserID: uuid.New(), AssistantID: uuid.New(), Epoch: 3,
	})
	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, 1, runner.calls)
}
