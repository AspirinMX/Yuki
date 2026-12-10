package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

// EngineConfig configures auxiliary agent models (Compact, Review Agent, Memory Curator).
type EngineConfig struct {
	CompactModel           string
	CompactReasoningEffort domain.ReasoningEffort
	CuratorModel           string
	CuratorReasoningEffort domain.ReasoningEffort
	CompactModelResolver   func(ctx context.Context) (string, domain.ReasoningEffort)
	PTCMode                PTCMode
}

// Engine executes the Codex-style 6-step Agent Loop cleanly without any infrastructure SDK dependency.
type Engine struct {
	cfg            EngineConfig
	store          Store
	programJournal ProgramJournal
	llm            LLMClient
	chat           ChatService
	media          MediaHydrator
	core           CoreMemoryService
	userMeta       UserMetaReader
	realtime       RealtimeBus
	push           PushNotifier
	reviewer       Reviewer
	toolAVC        ToolAVCEvaluator
	audit          AuditRecorder
	tools          []Tool
	dynamicTools   DynamicToolProvider
	nowFunc        func() time.Time
}

// EngineDeps groups injected ports for Engine.
type EngineDeps struct {
	Config         EngineConfig
	Store          Store
	ProgramJournal ProgramJournal
	LLM            LLMClient
	Chat           ChatService
	Media          MediaHydrator
	Core           CoreMemoryService
	UserMeta       UserMetaReader
	Realtime       RealtimeBus
	Push           PushNotifier
	Reviewer       Reviewer
	ToolAVC        ToolAVCEvaluator
	Audit          AuditRecorder
	Tools          []Tool
	DynamicTools   DynamicToolProvider
}

// NewEngine constructs the Codex-style Agent Loop Engine.
func NewEngine(deps EngineDeps) *Engine {
	return &Engine{
		cfg:            deps.Config,
		store:          deps.Store,
		programJournal: deps.ProgramJournal,
		llm:            deps.LLM,
		chat:           deps.Chat,
		media:          deps.Media,
		core:           deps.Core,
		userMeta:       deps.UserMeta,
		realtime:       deps.Realtime,
		push:           deps.Push,
		reviewer:       deps.Reviewer,
		toolAVC:        deps.ToolAVC,
		audit:          deps.Audit,
		tools:          deps.Tools,
		dynamicTools:   deps.DynamicTools,
		nowFunc:        time.Now,
	}
}

// RegisterTools appends additional tools after initialization.
func (e *Engine) RegisterTools(tools ...Tool) {
	e.tools = append(e.tools, tools...)
}

// ListAvailableTools returns static built-in/Tavily tools plus any user MCP tools.
func (e *Engine) ListAvailableTools(ctx context.Context, userID uuid.UUID) []ToolSpec {
	out := make([]ToolSpec, 0, len(e.tools)+4)
	for _, t := range e.tools {
		out = append(out, t.Spec())
	}
	if e.dynamicTools != nil {
		if dyn, err := e.dynamicTools.ListUserTools(ctx, userID, nil); err == nil {
			for _, t := range dyn {
				out = append(out, t.Spec())
			}
		}
	}
	return out
}

// StartRun creates a durable agent_runs row and broadcasts run.started.
func (e *Engine) StartRun(ctx context.Context, userID, assistantID uuid.UUID, workflowID, triggerType string) (Run, error) {
	run := Run{
		ID:          id.New(),
		UserID:      userID,
		AssistantID: assistantID,
		WorkflowID:  workflowID,
		TriggerType: triggerType,
		Status:      "running",
		StartedAt:   e.nowFunc().UTC(),
	}
	created, err := e.store.CreateRun(ctx, run)
	if err != nil {
		return Run{}, err
	}
	if e.realtime != nil {
		_ = e.realtime.PublishEvent(ctx, domain.Event{
			Type:        domain.EventRunStarted,
			UserID:      userID,
			AssistantID: assistantID,
			Data: map[string]any{
				"run_id":       created.ID,
				"trigger_type": triggerType,
			},
		})
	}
	return created, nil
}

// FinishRun marks an agent run terminal, resets assistant status to idle, and emits the corresponding WS event.
func (e *Engine) FinishRun(ctx context.Context, userID, assistantID, runID uuid.UUID, status string, errMsg string) error {
	var errJSON json.RawMessage
	if errMsg != "" {
		b, _ := json.Marshal(map[string]string{"message": errMsg})
		errJSON = b
	}
	if err := e.store.FinishRun(ctx, runID, status, errJSON); err != nil {
		return err
	}
	if e.realtime != nil {
		_ = e.realtime.SetAssistantStatus(ctx, userID, assistantID, domain.StatusIdle, "")
		evtType := domain.EventRunCompleted
		switch status {
		case "force_stopped":
			evtType = domain.EventRunForceStopped
		case "failed", "insufficient_credits":
			evtType = domain.EventRunFailed
		case "cancelled":
			evtType = domain.EventRunCancelled
		}
		_ = e.realtime.PublishEvent(ctx, domain.Event{
			Type:        evtType,
			UserID:      userID,
			AssistantID: assistantID,
			Data: map[string]any{
				"run_id": runID,
				"status": status,
				"error":  errMsg,
			},
		})
	}
	return nil
}

// StepInput holds parameters for one iteration of the 6-step Codex Agent Loop.
type StepInput struct {
	UserID         uuid.UUID
	AssistantID    uuid.UUID
	RunID          uuid.UUID
	StepNo         int
	PriorToolCalls int
	SoftWarnedAt   *int
	Inbox          StepInbox
}

// StepResult reports the outcome of one 6-step iteration back to the loop shell (Temporal or local runner).
type StepResult struct {
	StepNo       int
	Epoch        int
	Compacted    bool
	ToolCallCnt  int
	SoftWarnedAt *int
	HardStopped  bool
	Usage        LLMUsage
}

// ExecuteStep runs all 6 steps of one Codex-style Agent Loop iteration:
//  1. Assemble Context (L0 + encrypted reasoning verbatim + Base64 media hydration)
//  2. Build & Inject <system-reminder> (time, due schedules, new user messages, Core Memory delta, 500-step warn)
//  3. Check 80% Compact Threshold (800k default) and run self-sent synchronous Compact if needed
//  4. Request Upstream OpenAI Responses API (HTTP POST SSE, store=false, encrypted_content included)
//  5. Stream Response & Concurrently Execute Tools (non-streaming atomic send_message; high-risk via Review Agent)
//  6. Persist system_reminders, tool_calls, context_items, and usage stats atomically
func (e *Engine) ExecuteStep(ctx context.Context, in StepInput, onHeartbeat func()) (StepResult, error) {
	var plan *ProgramPlan
	if e.programJournal != nil {
		var err error
		plan, err = e.programJournal.LoadProgramPlan(ctx, in)
		if err != nil {
			return StepResult{}, fmt.Errorf("load program step: %w", err)
		}
		if plan != nil && plan.Completed != nil {
			return *plan.Completed, nil
		}
	}
	if e.realtime != nil {
		_ = e.realtime.PublishEvent(ctx, domain.Event{
			Type:        domain.EventRunStepStarted,
			UserID:      in.UserID,
			AssistantID: in.AssistantID,
			Data: map[string]any{
				"run_id":  in.RunID,
				"step_no": in.StepNo,
			},
		})
	}

	// A queued signal can arrive after its schedule has been deleted.
	if plan == nil && len(in.Inbox.DueSchedules) > 0 {
		due := make([]DueScheduleEvent, 0, len(in.Inbox.DueSchedules))
		for _, event := range in.Inbox.DueSchedules {
			if event.Kind != ScheduleKindWebhook && event.ScheduleID != uuid.Nil {
				err := e.chat.MarkScheduleTriggered(ctx, event.ScheduleID)
				if errors.Is(err, domain.ErrNotFound) {
					continue
				}
				if err != nil {
					return StepResult{}, err
				}
			}
			due = append(due, event)
		}
		in.Inbox.DueSchedules = due
		if in.StepNo == 1 && len(due) == 0 && len(in.Inbox.NewUserMsgSeqs) == 0 {
			return StepResult{StepNo: in.StepNo}, nil
		}
	}

	// === Step 1: Assemble Context ===
	assembled, err := e.AssembleContext(ctx, in.UserID, in.AssistantID)
	if err != nil {
		return StepResult{}, fmt.Errorf("step 1 assemble context: %w", err)
	}
	if plan != nil && plan.Epoch != assembled.Epoch {
		return StepResult{}, fmt.Errorf("assistant epoch changed while a program step was pending")
	}

	// Enforce hard-stop grace boundary AFTER soft warning (default 500 + 50 = 550).
	softWarn := assembled.Assistant.ModelConfig.SoftStepWarn
	hardGrace := assembled.Assistant.ModelConfig.HardStepGrace
	if plan == nil && softWarn > 0 && hardGrace > 0 && in.StepNo > softWarn+hardGrace {
		_, _ = e.chat.CreateSystemMessage(ctx, in.UserID, in.AssistantID,
			fmt.Sprintf("已连续执行 %d 步仍未完成，系统已自动中止本轮执行。你可以告诉我下一步希望如何处理。", in.StepNo-1),
			nil,
		)
		return StepResult{
			StepNo:       in.StepNo,
			Epoch:        assembled.Epoch,
			SoftWarnedAt: in.SoftWarnedAt,
			HardStopped:  true,
		}, nil
	}

	// === Step 2: Build & Inject <system-reminder> ===
	compacted := plan != nil && plan.Compacted
	var rem ReminderBuildResult
	if plan != nil {
		rem = plan.Reminder
	} else {
		rem, err = e.BuildStepReminder(ctx, assembled, in.RunID, in.StepNo, in.Inbox, in.StepNo == 1)
		if err != nil {
			return StepResult{}, fmt.Errorf("step 2 build reminder: %w", err)
		}
		if in.StepNo == 1 && len(in.Inbox.NewUserMsgSeqs) > 0 && len(in.Inbox.DueSchedules) == 0 && len(rem.UserMessageItems) == 0 {
			return StepResult{StepNo: in.StepNo}, nil
		}
	}

	// === Step 3: Check 80% Compact Threshold -> Self-Sent Synchronous Compact ===
	totalEstimated := assembled.EstimatedTokens + rem.AddedTokens
	if plan == nil && ShouldCompact(totalEstimated, assembled.Assistant.ModelConfig.MaxInputTokens, assembled.Assistant.ModelConfig.CompactRatio) {
		rebuilt, _, compactErr := e.CompactContext(ctx, in.UserID, in.AssistantID, assembled)
		if compactErr != nil {
			return StepResult{}, fmt.Errorf("step 3 compact context: %w", compactErr)
		}
		assembled = rebuilt
		compacted = true
		// Rebuild reminder against the fresh epoch so its epoch/core_rev metadata match cleanly.
		rem, err = e.BuildStepReminder(ctx, assembled, in.RunID, in.StepNo, in.Inbox, true)
		if err != nil {
			return StepResult{}, fmt.Errorf("step 2 rebuild reminder after compact: %w", err)
		}
	}

	finalInput := make([]LLMInputItem, 0, len(assembled.InputItems)+len(rem.UserLLMItems)+1)
	finalInput = append(finalInput, assembled.InputItems...)
	finalInput = append(finalInput, rem.UserLLMItems...)
	if rem.ReminderLLMItem != nil {
		finalInput = append(finalInput, *rem.ReminderLLMItem)
	}

	softWarnedAt := in.SoftWarnedAt
	if softWarn > 0 && in.StepNo >= softWarn && softWarnedAt == nil {
		w := in.StepNo
		softWarnedAt = &w
	}

	// === Step 4 & Step 5: Request Upstream LLM (HTTP SSE) + Concurrent Streaming Tool Execution ===
	execRes, err := e.runStreamAndTools(ctx, assembled, in, plan, compacted, rem, finalInput, onHeartbeat)
	if err != nil {
		return StepResult{}, fmt.Errorf("step 4-5 run llm & tools: %w", err)
	}

	// Fallback: some models return a normal final answer as output_text instead of
	// calling the send_message tool. For a user-triggered run, deliver that final
	// answer once if no send_message succeeded in this run so it is not silently lost.
	if len(execRes.ToolCalls) == 0 {
		if trace, traceErr := e.store.GetRunTrace(ctx, in.UserID, in.RunID); traceErr == nil && trace.Run.TriggerType == "user_message" {
			sent := false
			for _, tc := range trace.ToolCalls {
				if tc.ToolName == "send_message" && tc.Status == "succeeded" {
					sent = true
					break
				}
			}
			if !sent {
				if text := strings.TrimSpace(extractAssistantText(execRes.Response.OutputItems)); text != "" {
					rID := in.RunID
					var parts []chat.MessagePart
					if hasPendingSandboxToolCalls(trace.ToolCalls) {
						parts = []chat.MessagePart{
							{Type: "text", Text: text},
							{Type: "desktop_entry", Data: json.RawMessage(`{}`)},
						}
					}
					if _, msgErr := e.chat.CreateAssistantMessage(ctx, in.UserID, in.AssistantID, &rID, nil, text, parts, nil); msgErr != nil {
						return StepResult{}, fmt.Errorf("fallback final answer: %w", msgErr)
					}
				}
			}
		}
	}

	if execRes.Plan != nil {
		if execRes.Plan.Completed != nil {
			return *execRes.Plan.Completed, nil
		}
		rem = execRes.Plan.Reminder
		compacted = execRes.Plan.Compacted
	}
	result := StepResult{
		StepNo:       in.StepNo,
		Epoch:        assembled.Epoch,
		Compacted:    compacted,
		ToolCallCnt:  len(execRes.ToolOutputs),
		SoftWarnedAt: softWarnedAt,
		HardStopped:  false,
		Usage:        execRes.Response.Usage,
	}
	// === Step 6: Persist Messages, Tool Calls, System Reminders & Context Items ===
	if err := e.persistStep(ctx, assembled, in.RunID, in.StepNo, softWarnedAt, rem, execRes, result); err != nil {
		return StepResult{}, fmt.Errorf("step 6 persist step: %w", err)
	}
	return result, nil
}

// RunLoopToIdle executes the complete Codex-style loop in-process until no tool calls remain
// and the inbox is empty (or hard-stop/cancel triggers). Ideal for deterministic unit tests.
func (e *Engine) RunLoopToIdle(
	ctx context.Context,
	userID, assistantID uuid.UUID,
	workflowID, triggerType string,
	initialInbox StepInbox,
	drainMidLoopInbox func(completedStep int) StepInbox,
) (Run, error) {
	run, err := e.StartRun(ctx, userID, assistantID, workflowID, triggerType)
	if err != nil {
		return Run{}, err
	}

	inbox := initialInbox
	stepNo := 1
	priorToolCalls := 0
	var softWarnedAt *int

	for {
		if ctx.Err() != nil {
			_ = e.FinishRun(context.Background(), userID, assistantID, run.ID, "cancelled", ctx.Err().Error())
			return e.store.GetRun(context.Background(), userID, run.ID)
		}

		res, err := e.ExecuteStep(ctx, StepInput{
			UserID:         userID,
			AssistantID:    assistantID,
			RunID:          run.ID,
			StepNo:         stepNo,
			PriorToolCalls: priorToolCalls,
			SoftWarnedAt:   softWarnedAt,
			Inbox:          inbox,
		}, nil)
		if err != nil {
			_ = e.FinishRun(context.Background(), userID, assistantID, run.ID, "failed", err.Error())
			return run, err
		}
		softWarnedAt = res.SoftWarnedAt
		priorToolCalls += res.ToolCallCnt

		if res.HardStopped {
			_ = e.FinishRun(ctx, userID, assistantID, run.ID, "force_stopped", "exceeded post-warning grace steps")
			return e.store.GetRun(ctx, userID, run.ID)
		}

		// Drain any user messages or due schedules that arrived during this step.
		inbox = StepInbox{}
		if drainMidLoopInbox != nil {
			inbox = drainMidLoopInbox(stepNo)
		}

		if res.ToolCallCnt > 0 || !inbox.IsEmpty() {
			stepNo++
			continue
		}
		break
	}

	_ = e.FinishRun(ctx, userID, assistantID, run.ID, "completed", "")
	return e.store.GetRun(ctx, userID, run.ID)
}

// GetContextStatus returns current epoch usage relative to the 80% threshold and cache hit ratio.
func (e *Engine) GetContextStatus(ctx context.Context, userID, assistantID uuid.UUID) (ContextStatus, error) {
	assembled, err := e.AssembleContext(ctx, userID, assistantID)
	if err != nil {
		return ContextStatus{}, err
	}
	maxIn := assembled.Assistant.ModelConfig.MaxInputTokens
	threshold := domain.CompactThresholdTokens(maxIn, assembled.Assistant.ModelConfig.CompactRatio)
	lastIn, lastCached, _, _ := e.store.GetLatestRunUsage(ctx, userID, assistantID)
	var cacheHit float64
	if lastIn > 0 {
		cacheHit = float64(lastCached) / float64(lastIn)
	}
	var usageRatio float64
	if maxIn > 0 {
		usageRatio = float64(assembled.EstimatedTokens) / float64(maxIn)
	}
	return ContextStatus{
		AssistantID:         assistantID,
		CurrentEpoch:        assembled.Epoch,
		MaxInputTokens:      maxIn,
		CompactThreshold:    threshold,
		EstimatedTokens:     assembled.EstimatedTokens,
		UsageRatio:          usageRatio,
		ItemCount:           len(assembled.StoredItems),
		LastInputTokens:     lastIn,
		LastCachedTokens:    lastCached,
		PromptCacheHitRatio: cacheHit,
		LatestCheckpoint:    assembled.Checkpoint,
	}, nil
}

// CompactNow exposes manual compaction (POST /assistants/{id}/context/compact).
func (e *Engine) CompactNow(ctx context.Context, userID, assistantID uuid.UUID) (*ContextCheckpoint, error) {
	assembled, err := e.AssembleContext(ctx, userID, assistantID)
	if err != nil {
		return nil, err
	}
	_, cp, err := e.CompactContext(ctx, userID, assistantID, assembled)
	if e.realtime != nil {
		_ = e.realtime.SetAssistantStatus(ctx, userID, assistantID, domain.StatusIdle, "")
	}
	return cp, err
}

// ===== Inspection & Admin Queries =====

func (e *Engine) ListRuns(ctx context.Context, userID, assistantID uuid.UUID, limit, offset int) ([]Run, error) {
	return e.store.ListRuns(ctx, userID, assistantID, limit, offset)
}

func (e *Engine) GetRun(ctx context.Context, userID, runID uuid.UUID) (Run, error) {
	return e.store.GetRun(ctx, userID, runID)
}

func (e *Engine) GetRunTrace(ctx context.Context, userID, runID uuid.UUID) (RunTrace, error) {
	return e.store.GetRunTrace(ctx, userID, runID)
}

func (e *Engine) AdminListRuns(ctx context.Context, status string, minSteps, limit, offset int) ([]Run, error) {
	return e.store.AdminListRuns(ctx, status, minSteps, limit, offset)
}

func (e *Engine) AdminGetRunTrace(ctx context.Context, runID uuid.UUID) (RunTrace, error) {
	return e.store.AdminGetRunTrace(ctx, runID)
}

func (e *Engine) AdminListToolCalls(ctx context.Context, reviewDecision string, limit, offset int) ([]ToolCallRecord, error) {
	return e.store.AdminListToolCalls(ctx, reviewDecision, limit, offset)
}

func (e *Engine) GetAdminOverview(ctx context.Context) (AdminOverview, error) {
	return e.store.GetAdminOverview(ctx)
}
