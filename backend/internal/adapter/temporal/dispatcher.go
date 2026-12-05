package temporal

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	sdktemporal "go.temporal.io/sdk/temporal"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
)

// Dispatcher implements chat.LoopDispatcher, chat.ScheduleManager, and delivery/temporal.LoopSignaler
// while depending strictly on core/* packages (never importing delivery/*).
type Dispatcher struct {
	client      *Client
	idleTimeout time.Duration
}

// NewDispatcher creates a Temporal outbound dispatcher.
func NewDispatcher(c *Client, idleTimeout time.Duration) *Dispatcher {
	if idleTimeout <= 0 {
		idleTimeout = 15 * time.Minute
	}
	return &Dispatcher{
		client:      c,
		idleTimeout: idleTimeout,
	}
}

// SignalUserMessage wakes or signals the per-assistant durable Agent Loop via SignalWithStart.
func (d *Dispatcher) SignalUserMessage(ctx context.Context, userID, assistantID uuid.UUID, msgSeq int64, coalesceMS int) error {
	if d == nil || d.client == nil || d.client.SDK == nil {
		return nil
	}
	wfID := agent.WorkflowIDForAssistant(userID, assistantID)
	_, err := d.client.SDK.SignalWithStartWorkflow(
		ctx,
		wfID,
		agent.SigUserMessage,
		agent.UserMessageSignal{
			MessageSeq: msgSeq,
			CoalesceMS: coalesceMS,
		},
		client.StartWorkflowOptions{
			ID:        wfID,
			TaskQueue: d.client.TaskQueue,
		},
		agent.AssistantLoopWorkflowName,
		agent.LoopWorkflowInput{
			UserID:      userID,
			AssistantID: assistantID,
			IdleTimeout: d.idleTimeout,
			CoalesceMS:  coalesceMS,
		},
	)
	if err != nil {
		return fmt.Errorf("signal_with_start user_message: %w", err)
	}
	return nil
}

// SignalScheduleDue wakes or signals the assistant loop when a Temporal Schedule fires.
func (d *Dispatcher) SignalScheduleDue(ctx context.Context, userID, assistantID uuid.UUID, evt agent.DueScheduleEvent) error {
	if d == nil || d.client == nil || d.client.SDK == nil {
		return nil
	}
	wfID := agent.WorkflowIDForAssistant(userID, assistantID)
	_, err := d.client.SDK.SignalWithStartWorkflow(
		ctx,
		wfID,
		agent.SigScheduleDue,
		agent.ScheduleDueSignal{Event: evt},
		client.StartWorkflowOptions{
			ID:        wfID,
			TaskQueue: d.client.TaskQueue,
		},
		agent.AssistantLoopWorkflowName,
		agent.LoopWorkflowInput{
			UserID:      userID,
			AssistantID: assistantID,
			IdleTimeout: d.idleTimeout,
		},
	)
	if err != nil {
		return fmt.Errorf("signal_with_start schedule_due: %w", err)
	}
	return nil
}

// SignalCancel requests cancellation of the active agent run.
func (d *Dispatcher) SignalCancel(ctx context.Context, userID, assistantID uuid.UUID, runID *uuid.UUID) error {
	if d == nil || d.client == nil || d.client.SDK == nil {
		return nil
	}
	wfID := agent.WorkflowIDForAssistant(userID, assistantID)
	return d.client.SDK.SignalWorkflow(ctx, wfID, "", agent.SigCancel, agent.CancelSignal{RunID: runID})
}

// UpsertTemporalSchedule creates or updates a Temporal Schedule backing an assistant_schedules row.
func (d *Dispatcher) UpsertTemporalSchedule(ctx context.Context, sched chat.AssistantSchedule) error {
	if d == nil || d.client == nil || d.client.SDK == nil {
		return nil
	}
	spec := client.ScheduleSpec{
		TimeZoneName: sched.Timezone,
	}
	switch sched.ScheduleType {
	case chat.ScheduleTypeCron:
		spec.CronExpressions = []string{sched.CronExpr}
	case chat.ScheduleTypeInterval:
		if sched.IntervalMinutes == nil || *sched.IntervalMinutes <= 0 {
			return fmt.Errorf("interval schedule %s is missing interval_minutes", sched.ID)
		}
		spec.TimeZoneName = ""
		spec.Intervals = []client.ScheduleIntervalSpec{{
			Every: time.Duration(*sched.IntervalMinutes) * time.Minute,
		}}
	default:
		if sched.RunAt != nil {
			runAt := sched.RunAt.UTC()
			spec.Calendars = []client.ScheduleCalendarSpec{
				{
					Second:     []client.ScheduleRange{{Start: runAt.Second(), End: runAt.Second()}},
					Minute:     []client.ScheduleRange{{Start: runAt.Minute(), End: runAt.Minute()}},
					Hour:       []client.ScheduleRange{{Start: runAt.Hour(), End: runAt.Hour()}},
					DayOfMonth: []client.ScheduleRange{{Start: runAt.Day(), End: runAt.Day()}},
					Month:      []client.ScheduleRange{{Start: int(runAt.Month()), End: int(runAt.Month())}},
					Year:       []client.ScheduleRange{{Start: runAt.Year(), End: runAt.Year()}},
				},
			}
			spec.TimeZoneName = "UTC"
		}
	}

	action := &client.ScheduleWorkflowAction{
		ID:        "sched-trigger:" + sched.ID.String(),
		Workflow:  agent.ScheduleTriggerWorkflowName,
		TaskQueue: d.client.TaskQueue,
		Args: []any{agent.ScheduleTriggerInput{
			UserID:        sched.UserID,
			AssistantID:   sched.AssistantID,
			ScheduleID:    sched.ID,
			Name:          sched.Name,
			PromptPayload: sched.PromptPayload,
		}},
	}

	sc := d.client.SDK.ScheduleClient()
	handle := sc.GetHandle(ctx, sched.TemporalScheduleID)
	opts := client.ScheduleOptions{ID: sched.TemporalScheduleID, Spec: spec, Action: action, Paused: !sched.Enabled}
	if sched.ScheduleType == chat.ScheduleTypeOnce {
		opts.RemainingActions = 1
	}
	update := func() error {
		return handle.Update(ctx, client.ScheduleUpdateOptions{DoUpdate: func(in client.ScheduleUpdateInput) (*client.ScheduleUpdate, error) {
			current := in.Description.Schedule
			current.Action = action
			current.Spec = &spec
			current.State = &client.ScheduleState{
				Paused: opts.Paused, LimitedActions: opts.RemainingActions > 0, RemainingActions: opts.RemainingActions,
			}
			return &client.ScheduleUpdate{Schedule: &current}, nil
		}})
	}
	err := update()
	var missing *serviceerror.NotFound
	if !errors.As(err, &missing) {
		return err
	}
	_, err = sc.Create(ctx, opts)
	if errors.Is(err, sdktemporal.ErrScheduleAlreadyRunning) {
		return update()
	}
	return err
}

func (d *Dispatcher) PauseTemporalSchedule(ctx context.Context, temporalScheduleID string) error {
	if d == nil || d.client == nil || d.client.SDK == nil {
		return nil
	}
	err := d.client.SDK.ScheduleClient().GetHandle(ctx, temporalScheduleID).Pause(ctx, client.SchedulePauseOptions{Note: "Deleted in Yuki"})
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return nil
	}
	return err
}

func (d *Dispatcher) StopAssistantLoop(ctx context.Context, userID, assistantID uuid.UUID) error {
	if d == nil || d.client == nil || d.client.SDK == nil {
		return nil
	}
	err := d.client.SDK.CancelWorkflow(ctx, agent.WorkflowIDForAssistant(userID, assistantID), "")
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return nil
	}
	return err
}

func (d *Dispatcher) EnsureDeactivationSchedule(ctx context.Context) error {
	return d.ensurePeriodicSchedule(ctx, "yuki-resource-deactivation", "resource-deactivation", chat.DeactivationWorkflowName, 15*time.Second, 0, false)
}

// EnsureProactiveTickSchedule idempotently creates the cluster-unique Temporal Schedule
// driving periodic WeChat-friend spontaneous chat & NewsNow interest share scans.
func (d *Dispatcher) EnsureProactiveTickSchedule(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		interval = 10 * time.Minute
	}
	// The scan interval is configuration-driven. Replace an existing schedule so
	// changing PROACTIVE_SCAN_INTERVAL takes effect on the next worker restart.
	return d.ensurePeriodicSchedule(ctx, agent.ProactiveTickScheduleID, "proactive-tick", agent.ProactiveTickWorkflowName, interval, 2*time.Minute, true)
}

func (d *Dispatcher) EnsureSandboxSweepSchedule(ctx context.Context) error {
	return d.ensurePeriodicSchedule(ctx, "yuki-sandbox-sweep", "sandbox-sweep", sandbox.SweepWorkflowName, 30*time.Second, 0, false)
}

func (d *Dispatcher) EnsureMediaUploadSweepSchedule(ctx context.Context) error {
	return d.ensurePeriodicSchedule(ctx, "yuki-media-upload-sweep", "media-upload-sweep", media.SweepWorkflowName, 15*time.Minute, 0, false)
}

func (d *Dispatcher) ensurePeriodicSchedule(ctx context.Context, scheduleID, workflowID, workflowName string, interval, jitter time.Duration, replaceExisting bool) error {
	if d == nil || d.client == nil || d.client.SDK == nil {
		return nil
	}
	sc := d.client.SDK.ScheduleClient()
	handle := sc.GetHandle(ctx, scheduleID)
	if _, err := handle.Describe(ctx); err == nil {
		if !replaceExisting {
			return nil
		}
		if err := handle.Delete(ctx); err != nil {
			return fmt.Errorf("replace schedule %s: %w", scheduleID, err)
		}
	}
	_, err := sc.Create(ctx, client.ScheduleOptions{
		ID: scheduleID,
		Spec: client.ScheduleSpec{
			Intervals: []client.ScheduleIntervalSpec{
				{Every: interval},
			},
			Jitter: jitter,
		},
		Action: &client.ScheduleWorkflowAction{
			ID:        workflowID,
			Workflow:  workflowName,
			TaskQueue: d.client.TaskQueue,
		},
		Overlap: enumspb.SCHEDULE_OVERLAP_POLICY_SKIP,
	})
	if errors.Is(err, sdktemporal.ErrScheduleAlreadyRunning) {
		return nil
	}
	return err
}
