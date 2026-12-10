package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

// stepExecutionResult captures outputs produced by Step 4 & Step 5 before Step 6 persistence.
type stepExecutionResult struct {
	Response      LLMResponse
	ToolCalls     []ToolCallRecord
	ToolOutputs   []LLMInputItem // Ordered identically to original function_call items
	ToolCallByID  map[string]uuid.UUID
	InspectAssets []InspectAssetRef // Queued by media_inspect for next-step Base64 hydration
	Plan          *ProgramPlan
}

// runStreamAndTools executes Step 4 (HTTP POST SSE request to OpenAI Responses API) and
// Step 5 (streaming response + concurrent streaming tool execution upon output_item.done).
// Platform Invariant #6: send_message executes non-streaming atomically upon output_item.done.
// Platform Invariant #8: review_required tools pass through Review Agent inline before execution.
func (e *Engine) runStreamAndTools(
	ctx context.Context,
	assembled AssembledContext,
	in StepInput,
	plan *ProgramPlan,
	compacted bool,
	rem ReminderBuildResult,
	inputItems []LLMInputItem,
	onHeartbeat func(),
) (stepExecutionResult, error) {
	runID, stepNo, priorToolCalls := in.RunID, in.StepNo, in.PriorToolCalls
	recentGoal := extractRecentGoal(inputItems)
	userID := assembled.Assistant.UserID
	assistantID := assembled.Assistant.ID

	if e.realtime != nil {
		_ = e.realtime.SetAssistantStatus(ctx, userID, assistantID, domain.StatusTyping, "")
	}

	toolMap, toolSpecs := e.resolveStepTools(ctx, assembled.Assistant)

	req := LLMRequest{
		Model:             assembled.Assistant.ModelName,
		Instructions:      assembled.Instructions,
		Input:             inputItems,
		Tools:             toolSpecs,
		MaxOutputTokens:   assembled.Assistant.ModelConfig.MaxOutputTokens,
		ReasoningEffort:   assembled.Assistant.ModelConfig.ReasoningEffort,
		PromptCacheKey:    fmt.Sprintf("yuki:chat:%s:e%d", assistantID.String(), assembled.Epoch),
		ParallelToolCalls: true,
		AuditUserID:       userID.String(),
		AuditAssistantID:  assistantID.String(),
		AuditRunID:        runID.String(),
		AuditStepNo:       stepNo,
		BillingSource:     "chat",
		Billable:          true,
	}
	mode := e.cfg.PTCMode
	if plan != nil {
		mode = plan.Mode
	}
	if mode == PTCMixed || mode == PTCOnly {
		if toolMap["run_code"] != nil && e.programJournal != nil {
			return e.runProgramStep(ctx, assembled, in, req, toolMap, plan, mode, compacted, rem, recentGoal, onHeartbeat)
		}
		if plan != nil || mode == PTCOnly {
			return stepExecutionResult{}, fmt.Errorf("programmatic tools require a JS worker and a program journal")
		}
	}
	if e.programJournal != nil && e.toolAVC != nil {
		count, err := e.programJournal.CountPriorToolCalls(ctx, assistantID, runID, stepNo)
		if err != nil {
			return stepExecutionResult{}, fmt.Errorf("count prior tool calls: %w", err)
		}
		priorToolCalls = count
	}

	type toolOutcome struct {
		record        ToolCallRecord
		output        LLMInputItem
		inspectAssets []InspectAssetRef
	}

	var (
		mu             sync.Mutex
		wg             sync.WaitGroup
		callOrder      []string
		outcomes       = make(map[string]toolOutcome)
		runCallCounter atomic.Int64
		desktopPending = e.hasPendingSandboxActivity(ctx, userID, runID)
		desktopClaimed atomic.Bool
	)
	runCallCounter.Store(int64(priorToolCalls))

	dispatchTool := func(fc LLMInputItem) {
		callID := fc.CallID
		if callID == "" {
			callID = fc.ID
		}
		mu.Lock()
		callOrder = append(callOrder, callID)
		mu.Unlock()

		wg.Add(1)
		go func(call LLMInputItem, cid string) {
			defer wg.Done()
			tcID := id.New()
			started := e.nowFunc().UTC()
			rawArgs := json.RawMessage(call.Arguments)
			if !json.Valid(rawArgs) {
				rawArgs = json.RawMessage(`{}`)
			}

			rID := runID
			rec := ToolCallRecord{
				ID:             tcID,
				UserID:         userID,
				AssistantID:    assistantID,
				RunID:          &rID,
				Epoch:          assembled.Epoch,
				StepNo:         stepNo,
				ProviderCallID: cid,
				ToolName:       call.Name,
				Arguments:      rawArgs,
				Status:         "running",
				ReviewDecision: "skipped",
				StartedAt:      started,
			}

			scope := toolScope(assembled, runID, stepNo, tcID)
			if call.Name == "send_message" && desktopPending && desktopClaimed.CompareAndSwap(false, true) {
				scope.SuggestDesktopEntry = true
			}
			execRes := e.executeTool(ctx, scope, &rec, toolMap[call.Name], recentGoal, call.Arguments, func() int {
				return int(runCallCounter.Add(1) - 1)
			}, false)

			mu.Lock()
			outcomes[cid] = toolOutcome{
				record:        rec,
				output:        LLMInputItem{Type: "function_call_output", CallID: cid, Output: rec.OutputContent},
				inspectAssets: execRes.InspectAssets,
			}
			mu.Unlock()
		}(fc, callID)
	}

	resp, err := e.llm.StreamResponse(ctx, req, func(item LLMInputItem) {
		if item.Type == "function_call" {
			dispatchTool(item)
		}
	}, onHeartbeat)

	// Always wait for any already-dispatched tool goroutines before returning.
	wg.Wait()
	if err != nil {
		return stepExecutionResult{}, err
	}

	// If a mock/client returned function_calls without firing onItemDone, dispatch them now.
	for _, it := range resp.OutputItems {
		if it.Type == "function_call" {
			cid := it.CallID
			if cid == "" {
				cid = it.ID
			}
			mu.Lock()
			_, already := outcomes[cid]
			mu.Unlock()
			if !already {
				dispatchTool(it)
			}
		}
	}
	wg.Wait()

	result := stepExecutionResult{
		Response:     resp,
		ToolCalls:    make([]ToolCallRecord, 0, len(callOrder)),
		ToolOutputs:  make([]LLMInputItem, 0, len(callOrder)),
		ToolCallByID: make(map[string]uuid.UUID, len(callOrder)),
	}
	for _, cid := range callOrder {
		if out, ok := outcomes[cid]; ok {
			result.ToolCalls = append(result.ToolCalls, out.record)
			result.ToolOutputs = append(result.ToolOutputs, out.output)
			result.ToolCallByID[cid] = out.record.ID
			if len(out.inspectAssets) > 0 {
				result.InspectAssets = append(result.InspectAssets, out.inspectAssets...)
			}
		}
	}
	return result, nil
}

func (e *Engine) resolveStepTools(ctx context.Context, asst chat.Assistant) (map[string]Tool, []ToolSpec) {
	toolMap := make(map[string]Tool, len(e.tools)+4)
	specs := make([]ToolSpec, 0, len(e.tools)+4)
	for _, t := range e.tools {
		spec := t.Spec()
		if (spec.Name == "web_search" || spec.Name == "web_extract") && !asst.ToolConfig.TavilyEnabled {
			continue
		}
		toolMap[spec.Name] = t
		specs = append(specs, spec)
	}
	// An empty filter in ListUserTools is reserved for the account tool catalog.
	if e.dynamicTools != nil && len(asst.ToolConfig.MCPIDs) > 0 {
		if dynTools, err := e.dynamicTools.ListUserTools(ctx, asst.UserID, asst.ToolConfig.MCPIDs); err == nil {
			slices.SortFunc(dynTools, func(a, b Tool) int {
				return strings.Compare(a.Spec().Name, b.Spec().Name)
			})
			for _, t := range dynTools {
				spec := t.Spec()
				if _, exists := toolMap[spec.Name]; !exists {
					toolMap[spec.Name] = t
					specs = append(specs, spec)
				}
			}
		}
	}
	return toolMap, specs
}

func extractRecentGoal(items []LLMInputItem) string {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Type == "message" && items[i].Role == "user" {
			var parts []string
			for _, p := range items[i].Content {
				if p.Type == "input_text" && !strings.HasPrefix(strings.TrimSpace(p.Text), "<system-reminder") {
					parts = append(parts, p.Text)
				}
			}
			if len(parts) > 0 {
				return truncate(strings.Join(parts, "\n"), 600)
			}
		}
	}
	return ""
}

func mustMarshalJSON(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}
