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

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/pkg/id"
)

// stepExecutionResult captures outputs produced by Step 4 & Step 5 before Step 6 persistence.
type stepExecutionResult struct {
	Response      LLMResponse
	ToolCalls     []ToolCallRecord
	ToolOutputs   []LLMInputItem // Ordered identically to original function_call items
	ToolCallByID  map[string]uuid.UUID
	InspectAssets []InspectAssetRef // Queued by media_inspect for next-step Base64 hydration
}

// runStreamAndTools executes Step 4 (HTTP POST SSE request to OpenAI Responses API) and
// Step 5 (streaming response + concurrent streaming tool execution upon output_item.done).
// Platform Invariant #6: send_message executes non-streaming atomically upon output_item.done.
// Platform Invariant #8: review_required tools pass through Review Agent inline before execution.
func (e *Engine) runStreamAndTools(
	ctx context.Context,
	assembled AssembledContext,
	runID uuid.UUID,
	stepNo int,
	priorToolCalls int,
	inputItems []LLMInputItem,
	recentGoal string,
	onHeartbeat func(),
) (stepExecutionResult, error) {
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

			if e.realtime != nil {
				_ = e.realtime.SetAssistantStatus(ctx, userID, assistantID, domain.StatusRunningTool, call.Name)
				_ = e.realtime.PublishEvent(ctx, domain.Event{
					Type:        domain.EventRunToolStarted,
					UserID:      userID,
					AssistantID: assistantID,
					Data: map[string]any{
						"run_id":       runID,
						"tool_call_id": tcID,
						"tool_name":    call.Name,
					},
				})
			}

			tool, ok := toolMap[call.Name]
			if !ok {
				finished := e.nowFunc().UTC()
				rec.Status = "failed"
				rec.OutputContent = fmt.Sprintf(`{"error":"unknown tool %q"}`, call.Name)
				rec.DurationMS = int(finished.Sub(started).Milliseconds())
				rec.FinishedAt = &finished
				mu.Lock()
				outcomes[cid] = toolOutcome{
					record: rec,
					output: LLMInputItem{Type: "function_call_output", CallID: cid, Output: rec.OutputContent},
				}
				mu.Unlock()
				return
			}

			// Step 5a: Static Tool AVC pre-gate (centrally dispatched via Kafka yuki.risk.policy.v1).
			callIndex := int(runCallCounter.Add(1) - 1)
			forceReviewByPolicy := false
			if e.toolAVC != nil {
				avc := e.toolAVC.EvaluateTool(userID.String(), call.Name, call.Arguments, callIndex)
				switch avc.Action {
				case risk.ActionDeny:
					finished := e.nowFunc().UTC()
					rec.Status = "blocked_by_reviewer"
					rec.ReviewDecision = "deny"
					rec.ReviewReason = fmt.Sprintf("[risk_policy:%s] %s", avc.Rule, avc.Reason)
					blockedJSON, _ := json.Marshal(map[string]any{
						"status":         "blocked_by_policy",
						"rule":           avc.Rule,
						"policy_version": avc.PolicyVersion,
						"reason":         avc.Reason,
					})
					rec.OutputContent = string(blockedJSON)
					rec.DurationMS = int(finished.Sub(started).Milliseconds())
					rec.FinishedAt = &finished
					if e.audit != nil {
						metaBytes, _ := json.Marshal(map[string]any{
							"tool_name":      call.Name,
							"tool_call_id":   tcID.String(),
							"rule":           avc.Rule,
							"policy_version": avc.PolicyVersion,
							"reason":         avc.Reason,
							"step_no":        stepNo,
						})
						_ = e.audit.RecordHighVolume(ctx, audit.Event{
							Category:     audit.CategoryToolCallAVC,
							Action:       "tool.avc.policy_denied",
							Severity:     audit.SeverityHigh,
							Outcome:      audit.OutcomeDenied,
							ActorType:    audit.ActorAgent,
							ActorID:      userID.String(),
							TargetUserID: userID.String(),
							AssistantID:  assistantID.String(),
							RunID:        runID.String(),
							ResourceType: "tool",
							ResourceID:   call.Name,
							Metadata:     metaBytes,
						})
					}
					if e.realtime != nil {
						_ = e.realtime.PublishEvent(ctx, domain.Event{
							Type:        domain.EventRunToolReviewed,
							UserID:      userID,
							AssistantID: assistantID,
							Data: map[string]any{
								"run_id":          runID,
								"tool_call_id":    tcID,
								"tool_name":       call.Name,
								"review_decision": rec.ReviewDecision,
								"review_reason":   rec.ReviewReason,
							},
						})
					}
					mu.Lock()
					outcomes[cid] = toolOutcome{
						record: rec,
						output: LLMInputItem{Type: "function_call_output", CallID: cid, Output: rec.OutputContent},
					}
					mu.Unlock()
					return

				case risk.ActionRequireReview:
					forceReviewByPolicy = true
				}
			}

			// Step 5b: Route high-risk tools (or dynamically escalated tools) through Review Agent inline.
			needsReview := forceReviewByPolicy ||
				tool.Spec().Risk == RiskReviewRequired ||
				(assembled.Assistant.ToolConfig.ReviewPolicy == "strict" && call.Name != "send_message")
			if needsReview && e.reviewer != nil {
				decision, revErr := e.reviewer.ReviewToolCall(ctx, ReviewRequest{
					UserID:      userID,
					AssistantID: assistantID,
					RecentGoal:  recentGoal,
					ToolName:    call.Name,
					Arguments:   call.Arguments,
				})
				if revErr != nil {
					decision = ReviewDecision{Allow: false, Reason: fmt.Sprintf("reviewer error: %v", revErr)}
				}
				if decision.Allow {
					rec.ReviewDecision = "allow"
					rec.ReviewReason = decision.Reason
				} else {
					rec.ReviewDecision = "deny"
					rec.ReviewReason = decision.Reason
				}
				if e.audit != nil {
					action := "tool.avc.review_allow"
					severity := audit.SeverityInfo
					outcome := audit.OutcomeSuccess
					if !decision.Allow {
						action = "tool.avc.review_deny"
						severity = audit.SeverityHigh
						outcome = audit.OutcomeDenied
					}
					metaBytes, _ := json.Marshal(map[string]any{
						"tool_name":           call.Name,
						"tool_call_id":        tcID.String(),
						"review_decision":     rec.ReviewDecision,
						"review_reason":       rec.ReviewReason,
						"escalated_by_policy": forceReviewByPolicy,
						"step_no":             stepNo,
					})
					_ = e.audit.RecordHighVolume(ctx, audit.Event{
						Category:     audit.CategoryToolCallAVC,
						Action:       action,
						Severity:     severity,
						Outcome:      outcome,
						ActorType:    audit.ActorAgent,
						ActorID:      userID.String(),
						TargetUserID: userID.String(),
						AssistantID:  assistantID.String(),
						RunID:        runID.String(),
						ResourceType: "tool",
						ResourceID:   call.Name,
						Metadata:     metaBytes,
					})
				}
				if e.realtime != nil {
					_ = e.realtime.PublishEvent(ctx, domain.Event{
						Type:        domain.EventRunToolReviewed,
						UserID:      userID,
						AssistantID: assistantID,
						Data: map[string]any{
							"run_id":          runID,
							"tool_call_id":    tcID,
							"tool_name":       call.Name,
							"review_decision": rec.ReviewDecision,
							"review_reason":   rec.ReviewReason,
						},
					})
				}
				if !decision.Allow {
					finished := e.nowFunc().UTC()
					rec.Status = "blocked_by_reviewer"
					blockedJSON, _ := json.Marshal(map[string]any{
						"status": "blocked_by_reviewer",
						"reason": decision.Reason,
					})
					rec.OutputContent = string(blockedJSON)
					rec.DurationMS = int(finished.Sub(started).Milliseconds())
					rec.FinishedAt = &finished
					mu.Lock()
					outcomes[cid] = toolOutcome{
						record: rec,
						output: LLMInputItem{Type: "function_call_output", CallID: cid, Output: rec.OutputContent},
					}
					mu.Unlock()
					return
				}
			}

			var execRes ToolResult
			execErr := ctx.Err()
			if execErr == nil {
				_, execErr = e.chat.GetAssistant(ctx, userID, assistantID)
			}
			if execErr == nil {
				execRes, execErr = tool.Execute(ctx, ToolExecContext{
					UserID:      userID,
					AssistantID: assistantID,
					RunID:       runID,
					Epoch:       assembled.Epoch,
					StepNo:      stepNo,
					ToolCallID:  tcID,
					Assistant:   assembled.Assistant,
				}, rawArgs)
			}

			finished := e.nowFunc().UTC()
			rec.DurationMS = int(finished.Sub(started).Milliseconds())
			rec.FinishedAt = &finished
			rec.SentMessageID = execRes.SentMessageID
			if execErr != nil {
				rec.Status = "failed"
				errJSON, _ := json.Marshal(map[string]any{"error": execErr.Error()})
				rec.OutputContent = string(errJSON)
			} else if execRes.IsError {
				rec.Status = "failed"
				rec.OutputContent = execRes.Output
			} else {
				rec.Status = "succeeded"
				rec.OutputContent = execRes.Output
			}

			if e.realtime != nil {
				_ = e.realtime.PublishEvent(ctx, domain.Event{
					Type:        domain.EventRunToolFinished,
					UserID:      userID,
					AssistantID: assistantID,
					Data: map[string]any{
						"run_id":          runID,
						"tool_call_id":    tcID,
						"tool_name":       call.Name,
						"status":          rec.Status,
						"duration_ms":     rec.DurationMS,
						"sent_message_id": rec.SentMessageID,
					},
				})
			}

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
	if e.dynamicTools != nil {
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
