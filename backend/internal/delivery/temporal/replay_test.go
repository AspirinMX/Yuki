package temporal_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/proactive"
	delivtemporal "github.com/AspirinMX/yuki/internal/delivery/temporal"
	"github.com/AspirinMX/yuki/pkg/id"
)

func TestAssistantLoopWorkflowContinueAsNewPreservesStepState(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()

	userID := id.New()
	asstID := id.New()
	runID := id.New()

	var acts *delivtemporal.Activities
	env.RegisterWorkflow(delivtemporal.AssistantLoopWorkflow)

	env.OnActivity(acts.StartRunActivity, mock.Anything, mock.Anything).Return(agent.Run{
		ID:          runID,
		UserID:      userID,
		AssistantID: asstID,
	}, nil).Once()

	// Every step returns ToolCallCnt=1 so the loop runs 80 steps and triggers ContinueAsNew!
	env.OnActivity(acts.ExecuteStepActivity, mock.Anything, mock.Anything).Return(
		func(_ context.Context, in agent.StepInput) (agent.StepResult, error) {
			return agent.StepResult{StepNo: in.StepNo, Epoch: 1, ToolCallCnt: 1}, nil
		},
	).Times(80)

	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow(delivtemporal.SigUserMessage, delivtemporal.UserMessageSignal{MessageSeq: 1})
	}, 5*time.Millisecond)

	env.ExecuteWorkflow(delivtemporal.AssistantLoopWorkflow, delivtemporal.LoopWorkflowInput{
		UserID:      userID,
		AssistantID: asstID,
		IdleTimeout: 5 * time.Second,
	})

	require.True(t, env.IsWorkflowCompleted())
	err := env.GetWorkflowError()
	require.Error(t, err)

	var canErr *workflow.ContinueAsNewError
	require.True(t, errors.As(err, &canErr), "expected ContinueAsNewError after 80 steps, got: %v", err)
}

func TestScheduleTriggerWorkflowAndReplayerRegistration(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()

	var acts *delivtemporal.Activities
	env.RegisterWorkflow(delivtemporal.ScheduleTriggerWorkflow)
	env.OnActivity(acts.SignalScheduleDueActivity, mock.Anything, mock.Anything).Return(nil).Once()

	env.ExecuteWorkflow(delivtemporal.ScheduleTriggerWorkflow, delivtemporal.ScheduleTriggerInput{
		UserID:        id.New(),
		AssistantID:   id.New(),
		ScheduleID:    id.New(),
		Name:          "morning_brief",
		PromptPayload: "Summarize today's agenda",
	})
	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())

	// Verify WorkflowReplayer cleanly registers all durable workflows for history replay checks.
	replayer := worker.NewWorkflowReplayer()
	replayer.RegisterWorkflowWithOptions(delivtemporal.AssistantLoopWorkflow, workflow.RegisterOptions{Name: delivtemporal.AssistantLoopWorkflowName})
	replayer.RegisterWorkflowWithOptions(delivtemporal.ScheduleTriggerWorkflow, workflow.RegisterOptions{Name: delivtemporal.ScheduleTriggerWorkflowName})
	replayer.RegisterWorkflowWithOptions(delivtemporal.ProactiveTickWorkflow, workflow.RegisterOptions{Name: delivtemporal.ProactiveTickWorkflowName})
	require.NotNil(t, replayer)
}

func TestProactiveTickWorkflowExecutesActivity(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()

	var acts *delivtemporal.Activities
	env.RegisterWorkflow(delivtemporal.ProactiveTickWorkflow)
	env.OnActivity(acts.RunProactiveTickActivity, mock.Anything).Return(proactive.DispatchStats{
		UsersScanned: 3,
		ChatSent:     1,
		NewsSent:     1,
		SkippedGate:  1,
	}, nil).Once()

	env.ExecuteWorkflow(delivtemporal.ProactiveTickWorkflow)
	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())

	var stats proactive.DispatchStats
	require.NoError(t, env.GetWorkflowResult(&stats))
	require.Equal(t, 3, stats.UsersScanned)
	require.Equal(t, 1, stats.ChatSent)
	require.Equal(t, 1, stats.NewsSent)
}
