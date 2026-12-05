package temporal_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/testsuite"

	"github.com/AspirinMX/yuki/internal/core/agent"
	delivtemporal "github.com/AspirinMX/yuki/internal/delivery/temporal"
	"github.com/AspirinMX/yuki/pkg/id"
)

type sandboxMaintenanceSpy struct {
	actions []string
}

func (s *sandboxMaintenanceSpy) CollectAVCDenials(context.Context, int) error {
	s.actions = append(s.actions, "collect")
	return errors.New("guest temporarily unavailable")
}

func (s *sandboxMaintenanceSpy) PauseIdleSandboxes(context.Context, int) (int, error) {
	s.actions = append(s.actions, "pause")
	return 1, nil
}

func TestSandboxSweepWorkflowPausesEvenWhenAVCCollectionFails(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	maintenance := &sandboxMaintenanceSpy{}
	activities := &delivtemporal.Activities{Sandbox: maintenance}
	env.RegisterActivity(activities.SweepSandboxesActivity)
	env.ExecuteWorkflow(delivtemporal.SandboxSweepWorkflow)
	require.ErrorContains(t, env.GetWorkflowError(), "guest temporarily unavailable")
	require.Equal(t, []string{"collect", "pause"}, maintenance.actions)
}

func TestAssistantLoopWorkflowDebounceAndMidRunInjection(t *testing.T) {
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()

	userID := id.New()
	asstID := id.New()
	runID := id.New()
	schedID := id.New()

	var acts *delivtemporal.Activities
	env.RegisterWorkflow(delivtemporal.AssistantLoopWorkflow)

	env.OnActivity(acts.StartRunActivity, mock.Anything, mock.Anything).Return(agent.Run{
		ID:          runID,
		UserID:      userID,
		AssistantID: asstID,
		Status:      "running",
	}, nil).Once()

	var step1Inbox, step2Inbox agent.StepInbox
	stepCount := 0
	env.OnActivity(acts.ExecuteStepActivity, mock.Anything, mock.Anything).Return(
		func(_ context.Context, in agent.StepInput) (agent.StepResult, error) {
			stepCount++
			if stepCount == 1 {
				step1Inbox = in.Inbox
				// Simulate a user message and a due schedule arriving WHILE Step 1 is executing.
				env.SignalWorkflow(delivtemporal.SigUserMessage, delivtemporal.UserMessageSignal{MessageSeq: 3, CoalesceMS: 500})
				env.SignalWorkflow(delivtemporal.SigScheduleDue, delivtemporal.ScheduleDueSignal{
					Event: agent.DueScheduleEvent{
						ScheduleID:    schedID,
						Name:          "drink_water",
						PromptPayload: "remind user to drink water",
					},
				})
				return agent.StepResult{StepNo: 1, Epoch: 1, ToolCallCnt: 1}, nil
			}
			step2Inbox = in.Inbox
			return agent.StepResult{StepNo: 2, Epoch: 1, ToolCallCnt: 0}, nil
		},
	).Twice()

	env.OnActivity(acts.FinishRunActivity, mock.Anything, mock.MatchedBy(func(in delivtemporal.FinishRunActivityInput) bool {
		return in.RunID == runID && in.Status == "completed"
	})).Return(nil).Once()

	env.OnActivity(acts.CurateWorkingMemoryActivity, mock.Anything, mock.Anything).Return(nil).Once()

	// Send two rapid user messages while idle (should coalesce into Step 1!).
	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow(delivtemporal.SigUserMessage, delivtemporal.UserMessageSignal{MessageSeq: 1, CoalesceMS: 500})
	}, 10*time.Millisecond)
	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow(delivtemporal.SigUserMessage, delivtemporal.UserMessageSignal{MessageSeq: 2, CoalesceMS: 500})
	}, 200*time.Millisecond)

	env.ExecuteWorkflow(delivtemporal.AssistantLoopWorkflow, delivtemporal.LoopWorkflowInput{
		UserID:      userID,
		AssistantID: asstID,
		IdleTimeout: 5 * time.Second,
	})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
	require.Equal(t, []int64{1, 2}, step1Inbox.NewUserMsgSeqs)
	require.Equal(t, []int64{3}, step2Inbox.NewUserMsgSeqs)
	require.Len(t, step2Inbox.DueSchedules, 1)
	require.Equal(t, schedID, step2Inbox.DueSchedules[0].ScheduleID)
}

func TestAssistantLoopWorkflowHardStop(t *testing.T) {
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

	env.OnActivity(acts.ExecuteStepActivity, mock.Anything, mock.Anything).Return(agent.StepResult{
		StepNo:      551,
		HardStopped: true,
	}, nil).Once()

	env.OnActivity(acts.FinishRunActivity, mock.Anything, mock.MatchedBy(func(in delivtemporal.FinishRunActivityInput) bool {
		return in.Status == "force_stopped"
	})).Return(nil).Once()

	env.RegisterDelayedCallback(func() {
		env.SignalWorkflow(delivtemporal.SigUserMessage, delivtemporal.UserMessageSignal{MessageSeq: 1})
	}, 5*time.Millisecond)

	env.ExecuteWorkflow(delivtemporal.AssistantLoopWorkflow, delivtemporal.LoopWorkflowInput{
		UserID:      userID,
		AssistantID: asstID,
		IdleTimeout: 2 * time.Second,
	})

	require.True(t, env.IsWorkflowCompleted())
	require.NoError(t, env.GetWorkflowError())
}
