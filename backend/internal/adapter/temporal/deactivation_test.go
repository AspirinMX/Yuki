package temporal_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	temporaladapter "github.com/AspirinMX/yuki/internal/adapter/temporal"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/pkg/id"
)

func TestTemporalScheduleSoftDeactivation(t *testing.T) {
	address := os.Getenv("YUKI_TEST_DELETION_TEMPORAL")
	if address == "" {
		t.Skip("set YUKI_TEST_DELETION_TEMPORAL for integration coverage")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	tc, err := temporaladapter.Dial(address, "default", "yuki-deactivation-test", nil)
	require.NoError(t, err)
	defer tc.Close()
	disp := temporaladapter.NewDispatcher(tc, time.Minute)
	schedule := chat.AssistantSchedule{
		ID: id.New(), UserID: id.New(), AssistantID: id.New(), TemporalScheduleID: "test-soft-delete-" + id.New().String(),
		ScheduleType: chat.ScheduleTypeCron, CronExpr: "0 1 * * *", Timezone: "UTC", Name: "test", PromptPayload: "test", Enabled: true,
	}
	require.NoError(t, disp.UpsertTemporalSchedule(ctx, schedule))
	handle := tc.SDK.ScheduleClient().GetHandle(ctx, schedule.TemporalScheduleID)
	desc, err := handle.Describe(ctx)
	require.NoError(t, err)
	require.False(t, desc.Schedule.State.Paused)
	// Update in place, then pause twice while preserving the schedule.
	schedule.CronExpr = "0 2 * * *"
	require.NoError(t, disp.UpsertTemporalSchedule(ctx, schedule))
	require.NoError(t, disp.PauseTemporalSchedule(ctx, schedule.TemporalScheduleID))
	require.NoError(t, disp.PauseTemporalSchedule(ctx, schedule.TemporalScheduleID))
	desc, err = handle.Describe(ctx)
	require.NoError(t, err)
	require.True(t, desc.Schedule.State.Paused)
	require.NotNil(t, desc.Schedule.Action)
	require.NoError(t, disp.PauseTemporalSchedule(ctx, id.New().String()))
	require.NoError(t, disp.StopAssistantLoop(ctx, schedule.UserID, schedule.AssistantID))

	w := worker.New(tc.SDK, tc.TaskQueue, worker.Options{})
	w.RegisterWorkflow(waitForDeletion)
	require.NoError(t, w.Start())
	defer w.Stop()
	run, err := tc.SDK.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID: agent.WorkflowIDForAssistant(schedule.UserID, schedule.AssistantID), TaskQueue: tc.TaskQueue,
	}, waitForDeletion)
	require.NoError(t, err)
	require.NoError(t, disp.StopAssistantLoop(ctx, schedule.UserID, schedule.AssistantID))
	require.True(t, temporal.IsCanceledError(run.Get(ctx, nil)))
}

func waitForDeletion(ctx workflow.Context) error {
	return workflow.Sleep(ctx, time.Hour)
}
