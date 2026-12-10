package temporal

import (
	"strings"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/proactive"
)

const (
	defaultIdleTimeout       = 15 * time.Minute
	maxStepsBeforeContinueAs = 80
	DesktopSweepWorkflowName = "DesktopSweepWorkflow"
)

// Register registers the durable Codex Agent Loop workflows and activities on a Temporal Worker.
func Register(w worker.Worker, acts *Activities) {
	w.RegisterWorkflowWithOptions(AssistantLoopWorkflow, workflow.RegisterOptions{Name: AssistantLoopWorkflowName})
	w.RegisterWorkflowWithOptions(ScheduleTriggerWorkflow, workflow.RegisterOptions{Name: ScheduleTriggerWorkflowName})
	w.RegisterWorkflowWithOptions(ProactiveTickWorkflow, workflow.RegisterOptions{Name: ProactiveTickWorkflowName})
	w.RegisterWorkflowWithOptions(DesktopSweepWorkflow, workflow.RegisterOptions{Name: DesktopSweepWorkflowName})
	w.RegisterActivity(acts.SweepDesktopsActivity)
	w.RegisterActivity(acts.StartRunActivity)
	w.RegisterActivity(acts.ExecuteStepActivity)
	w.RegisterActivity(acts.FinishRunActivity)
	w.RegisterActivity(acts.CurateCoreMemoryActivity)
	w.RegisterActivity(acts.SignalScheduleDueActivity)
	w.RegisterActivity(acts.RunProactiveTickActivity)
	w.RegisterWorkflowWithOptions(MediaUploadSweepWorkflow, workflow.RegisterOptions{Name: media.SweepWorkflowName})
	w.RegisterActivity(acts.SweepMediaUploadsActivity)
	w.RegisterWorkflowWithOptions(ResourceDeactivationWorkflow, workflow.RegisterOptions{Name: chat.DeactivationWorkflowName})
	w.RegisterActivity(acts.SweepDeactivationsActivity)
}

func ResourceDeactivationWorkflow(ctx workflow.Context) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 5 * time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 1},
	})
	var acts *Activities
	return workflow.ExecuteActivity(ctx, acts.SweepDeactivationsActivity).Get(ctx, nil)
}

func DesktopSweepWorkflow(ctx workflow.Context) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 5 * time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 1},
	})
	var acts *Activities
	return workflow.ExecuteActivity(ctx, acts.SweepDesktopsActivity).Get(ctx, nil)
}

func MediaUploadSweepWorkflow(ctx workflow.Context) error {
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 5 * time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 1},
	})
	var acts *Activities
	return workflow.ExecuteActivity(ctx, acts.SweepMediaUploadsActivity).Get(ctx, nil)
}

// ProactiveTickWorkflow is invoked by a cluster-unique Temporal Schedule to evaluate
// spontaneous friend check-ins and interest-matched NewsNow shares across active users.
func ProactiveTickWorkflow(ctx workflow.Context) (proactive.DispatchStats, error) {
	ao := workflow.ActivityOptions{
		StartToCloseTimeout: 3 * time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    2 * time.Second,
			BackoffCoefficient: 2.0,
			MaximumAttempts:    3,
		},
	}
	ctx = workflow.WithActivityOptions(ctx, ao)
	var acts *Activities
	var stats proactive.DispatchStats
	err := workflow.ExecuteActivity(ctx, acts.RunProactiveTickActivity).Get(ctx, &stats)
	return stats, err
}

// ScheduleTriggerWorkflow is the tiny entry target for Temporal Schedules; it simply forwards
// the due event into the assistant's durable AssistantLoopWorkflow via SignalWithStart.
func ScheduleTriggerWorkflow(ctx workflow.Context, in ScheduleTriggerInput) error {
	ao := workflow.ActivityOptions{
		StartToCloseTimeout: 30 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    time.Second,
			BackoffCoefficient: 2.0,
			MaximumAttempts:    5,
		},
	}
	ctx = workflow.WithActivityOptions(ctx, ao)
	var acts *Activities
	return workflow.ExecuteActivity(ctx, acts.SignalScheduleDueActivity, in).Get(ctx, nil)
}

// AssistantLoopWorkflow is the thin durable runtime shell around the Codex-style 6-step Agent Loop.
// It provides:
//   - Per-assistant strict serialization (WorkflowID = assistant-loop:{uid}:{aid})
//   - User message coalescing (debounce) when idle; immediate wakeup for due schedules
//   - Signal buffering while running so new user messages & due schedules enter Step 2 <system-reminder>
//   - Seamless ContinueAsNew for 500+ step long-running loops
//   - Clean idle hibernation after IdleTimeout
func AssistantLoopWorkflow(ctx workflow.Context, in LoopWorkflowInput) error {
	if in.IdleTimeout <= 0 {
		in.IdleTimeout = defaultIdleTimeout
	}

	userMsgCh := workflow.GetSignalChannel(ctx, SigUserMessage)
	schedDueCh := workflow.GetSignalChannel(ctx, SigScheduleDue)
	cancelCh := workflow.GetSignalChannel(ctx, SigCancel)

	inbox := in.PendingInbox
	coalesceMS := in.CoalesceMS
	activeRunID := in.ActiveRunID
	stepNo := in.StepNo
	softWarnedAt := in.SoftWarnedAt

	drainSignalsNonBlocking := func() (gotUser bool, gotSchedule bool, cancelled bool) {
		for {
			var um UserMessageSignal
			if !userMsgCh.ReceiveAsync(&um) {
				break
			}
			gotUser = true
			inbox.NewUserMsgSeqs = append(inbox.NewUserMsgSeqs, um.MessageSeq)
			if um.CoalesceMS > 0 {
				coalesceMS = um.CoalesceMS
			}
		}
		for {
			var sd ScheduleDueSignal
			if !schedDueCh.ReceiveAsync(&sd) {
				break
			}
			gotSchedule = true
			inbox.DueSchedules = append(inbox.DueSchedules, sd.Event)
		}
		for {
			var cs CancelSignal
			if !cancelCh.ReceiveAsync(&cs) {
				break
			}
			if cs.RunID == nil || (activeRunID != nil && *cs.RunID == *activeRunID) {
				cancelled = true
			}
		}
		return gotUser, gotSchedule, cancelled
	}

	shortActOpts := workflow.ActivityOptions{
		StartToCloseTimeout: 30 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    time.Second,
			BackoffCoefficient: 2.0,
			MaximumAttempts:    3,
		},
	}
	stepActOpts := workflow.ActivityOptions{
		StartToCloseTimeout: 15 * time.Minute,
		HeartbeatTimeout:    45 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:    2 * time.Second,
			BackoffCoefficient: 2.0,
			MaximumInterval:    30 * time.Second,
			MaximumAttempts:    3,
		},
	}
	curatorActOpts := workflow.ActivityOptions{
		StartToCloseTimeout: 3 * time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval: 2 * time.Second,
			MaximumAttempts: 2,
		},
	}

	var acts *Activities
	stepsSinceCAN := 0

	for {
		_, _, _ = drainSignalsNonBlocking()

		// 1. If idle and inbox is empty, wait for a new trigger signal or hibernate on idle timeout.
		if activeRunID == nil && inbox.IsEmpty() {
			timedOut := false
			timerCtx, cancelTimer := workflow.WithCancel(ctx)
			timerFut := workflow.NewTimer(timerCtx, in.IdleTimeout)

			sel := workflow.NewSelector(ctx)
			sel.AddReceive(userMsgCh, func(c workflow.ReceiveChannel, _ bool) {
				var um UserMessageSignal
				c.Receive(ctx, &um)
				inbox.NewUserMsgSeqs = append(inbox.NewUserMsgSeqs, um.MessageSeq)
				if um.CoalesceMS > 0 {
					coalesceMS = um.CoalesceMS
				}
			})
			sel.AddReceive(schedDueCh, func(c workflow.ReceiveChannel, _ bool) {
				var sd ScheduleDueSignal
				c.Receive(ctx, &sd)
				inbox.DueSchedules = append(inbox.DueSchedules, sd.Event)
			})
			sel.AddReceive(cancelCh, func(c workflow.ReceiveChannel, _ bool) {
				var cs CancelSignal
				c.Receive(ctx, &cs)
			})
			sel.AddFuture(timerFut, func(f workflow.Future) {
				if err := f.Get(ctx, nil); err == nil {
					timedOut = true
				}
			})
			sel.Select(ctx)
			cancelTimer()

			if timedOut {
				// Drain any signal that raced with the idle timer before exiting cleanly.
				_, _, _ = drainSignalsNonBlocking()
				if inbox.IsEmpty() {
					return nil
				}
			}
			continue
		}

		// 2. Starting a brand-new run from idle: apply debounce ONLY for pure user messages (schedules wake immediately).
		if activeRunID == nil {
			if len(inbox.DueSchedules) == 0 && len(inbox.NewUserMsgSeqs) > 0 && coalesceMS > 0 {
				debounceDur := time.Duration(coalesceMS) * time.Millisecond
				for {
					timerCtx, cancelTimer := workflow.WithCancel(ctx)
					debounceFut := workflow.NewTimer(timerCtx, debounceDur)
					gotMoreUser := false
					gotSchedule := false

					sel := workflow.NewSelector(ctx)
					sel.AddReceive(userMsgCh, func(c workflow.ReceiveChannel, _ bool) {
						var um UserMessageSignal
						c.Receive(ctx, &um)
						inbox.NewUserMsgSeqs = append(inbox.NewUserMsgSeqs, um.MessageSeq)
						gotMoreUser = true
					})
					sel.AddReceive(schedDueCh, func(c workflow.ReceiveChannel, _ bool) {
						var sd ScheduleDueSignal
						c.Receive(ctx, &sd)
						inbox.DueSchedules = append(inbox.DueSchedules, sd.Event)
						gotSchedule = true
					})
					sel.AddFuture(debounceFut, func(f workflow.Future) {
						_ = f.Get(ctx, nil)
					})
					sel.Select(ctx)
					cancelTimer()

					if gotSchedule || !gotMoreUser {
						break
					}
				}
			}

			triggerType := "user_message"
			if len(inbox.DueSchedules) > 0 && len(inbox.NewUserMsgSeqs) == 0 {
				allWebhooks := true
				for _, ds := range inbox.DueSchedules {
					if ds.Kind != agent.ScheduleKindWebhook {
						allWebhooks = false
						break
					}
				}
				if allWebhooks {
					triggerType = "webhook"
				} else {
					triggerType = "schedule"
				}
			}

			var run agent.Run
			err := workflow.ExecuteActivity(
				workflow.WithActivityOptions(ctx, shortActOpts),
				acts.StartRunActivity,
				StartRunActivityInput{
					UserID:      in.UserID,
					AssistantID: in.AssistantID,
					WorkflowID:  workflow.GetInfo(ctx).WorkflowExecution.ID,
					TriggerType: triggerType,
				},
			).Get(ctx, &run)
			if err != nil {
				return err
			}
			rID := run.ID
			activeRunID = &rID
			stepNo = 1
			softWarnedAt = nil
		}

		// 3. Execute one 6-step Codex iteration while listening concurrently for cancellation.
		stepInbox := inbox
		inbox = agent.StepInbox{}

		stepCtx, cancelStep := workflow.WithCancel(workflow.WithActivityOptions(ctx, stepActOpts))
		stepFut := workflow.ExecuteActivity(stepCtx, acts.ExecuteStepActivity, agent.StepInput{
			UserID:       in.UserID,
			AssistantID:  in.AssistantID,
			RunID:        *activeRunID,
			StepNo:       stepNo,
			SoftWarnedAt: softWarnedAt,
			Inbox:        stepInbox,
		})

		stepDone := false
		cancelled := false
		for !stepDone {
			sel := workflow.NewSelector(ctx)
			sel.AddFuture(stepFut, func(f workflow.Future) {
				stepDone = true
			})
			sel.AddReceive(userMsgCh, func(c workflow.ReceiveChannel, _ bool) {
				// Message arrived mid-execution: buffer for next iteration's Step 2 <system-reminder>.
				var um UserMessageSignal
				c.Receive(ctx, &um)
				inbox.NewUserMsgSeqs = append(inbox.NewUserMsgSeqs, um.MessageSeq)
			})
			sel.AddReceive(schedDueCh, func(c workflow.ReceiveChannel, _ bool) {
				// Schedule became due mid-execution: buffer for next iteration's Step 2 <system-reminder>.
				var sd ScheduleDueSignal
				c.Receive(ctx, &sd)
				inbox.DueSchedules = append(inbox.DueSchedules, sd.Event)
			})
			sel.AddReceive(cancelCh, func(c workflow.ReceiveChannel, _ bool) {
				var cs CancelSignal
				c.Receive(ctx, &cs)
				if cs.RunID == nil || *cs.RunID == *activeRunID {
					cancelled = true
					cancelStep()
				}
			})
			sel.Select(ctx)
		}

		var stepRes agent.StepResult
		stepErr := stepFut.Get(ctx, &stepRes)
		cancelStep()

		// Drain any signals that arrived right as the step completed.
		_, _, lateCancel := drainSignalsNonBlocking()
		if lateCancel {
			cancelled = true
		}

		if cancelled || temporal.IsCanceledError(stepErr) {
			finishedRun := *activeRunID
			activeRunID = nil
			stepNo = 0
			softWarnedAt = nil
			_ = workflow.ExecuteActivity(
				workflow.WithActivityOptions(ctx, shortActOpts),
				acts.FinishRunActivity,
				FinishRunActivityInput{
					UserID:      in.UserID,
					AssistantID: in.AssistantID,
					RunID:       finishedRun,
					Status:      "cancelled",
					ErrorMsg:    "cancelled by user",
				},
			).Get(ctx, nil)
			continue
		}

		if stepErr != nil {
			finishedRun := *activeRunID
			activeRunID = nil
			stepNo = 0
			softWarnedAt = nil
			status := "failed"
			msg := stepErr.Error()
			lower := strings.ToLower(msg)
			if strings.Contains(lower, "insufficient credits") || strings.Contains(lower, "credit account is frozen") {
				status = "insufficient_credits"
			}
			_ = workflow.ExecuteActivity(
				workflow.WithActivityOptions(ctx, shortActOpts),
				acts.FinishRunActivity,
				FinishRunActivityInput{
					UserID:      in.UserID,
					AssistantID: in.AssistantID,
					RunID:       finishedRun,
					Status:      status,
					ErrorMsg:    msg,
				},
			).Get(ctx, nil)
			continue
		}

		softWarnedAt = stepRes.SoftWarnedAt
		stepsSinceCAN++

		if stepRes.HardStopped {
			finishedRun := *activeRunID
			activeRunID = nil
			stepNo = 0
			softWarnedAt = nil
			_ = workflow.ExecuteActivity(
				workflow.WithActivityOptions(ctx, shortActOpts),
				acts.FinishRunActivity,
				FinishRunActivityInput{
					UserID:      in.UserID,
					AssistantID: in.AssistantID,
					RunID:       finishedRun,
					Status:      "force_stopped",
					ErrorMsg:    "exceeded post-warning grace steps",
				},
			).Get(ctx, nil)
			continue
		}

		// Continue loop if the step executed tool calls OR new user messages/due schedules arrived!
		if stepRes.ToolCallCnt > 0 || !inbox.IsEmpty() {
			stepNo++
			if stepsSinceCAN >= maxStepsBeforeContinueAs || workflow.GetInfo(ctx).GetContinueAsNewSuggested() {
				_, _, _ = drainSignalsNonBlocking()
				return workflow.NewContinueAsNewError(ctx, AssistantLoopWorkflow, LoopWorkflowInput{
					UserID:       in.UserID,
					AssistantID:  in.AssistantID,
					IdleTimeout:  in.IdleTimeout,
					ActiveRunID:  activeRunID,
					StepNo:       stepNo,
					SoftWarnedAt: softWarnedAt,
					PendingInbox: inbox,
					CoalesceMS:   coalesceMS,
				})
			}
			continue
		}

		// Turn completed cleanly: mark finished & invoke Memory Curator asynchronously (best-effort).
		finishedRun := *activeRunID
		activeRunID = nil
		stepNo = 0
		softWarnedAt = nil

		_ = workflow.ExecuteActivity(
			workflow.WithActivityOptions(ctx, shortActOpts),
			acts.FinishRunActivity,
			FinishRunActivityInput{
				UserID:      in.UserID,
				AssistantID: in.AssistantID,
				RunID:       finishedRun,
				Status:      "completed",
			},
		).Get(ctx, nil)

		_ = workflow.ExecuteActivity(
			workflow.WithActivityOptions(ctx, curatorActOpts),
			acts.CurateCoreMemoryActivity,
			CurateCoreMemoryInput{
				UserID:      in.UserID,
				AssistantID: in.AssistantID,
				RunID:       finishedRun,
			},
		).Get(ctx, nil)

		if stepsSinceCAN >= maxStepsBeforeContinueAs || workflow.GetInfo(ctx).GetContinueAsNewSuggested() {
			_, _, _ = drainSignalsNonBlocking()
			return workflow.NewContinueAsNewError(ctx, AssistantLoopWorkflow, LoopWorkflowInput{
				UserID:       in.UserID,
				AssistantID:  in.AssistantID,
				IdleTimeout:  in.IdleTimeout,
				PendingInbox: inbox,
				CoalesceMS:   coalesceMS,
			})
		}
	}
}
