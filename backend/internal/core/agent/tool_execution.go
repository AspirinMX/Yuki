package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/risk"
)

func (e *Engine) executeTool(ctx context.Context, execCtx ToolExecContext, rec *ToolCallRecord, tool Tool, recentGoal, policyArgs string, nextCallIndex func() int, validate bool) ToolResult {
	userID, assistantID, runID, stepNo := execCtx.UserID, execCtx.AssistantID, execCtx.RunID, execCtx.StepNo
	started := rec.StartedAt
	if e.realtime != nil {
		_ = e.realtime.SetAssistantStatus(ctx, userID, assistantID, domain.StatusRunningTool, rec.ToolName)
		_ = e.realtime.PublishEvent(ctx, domain.Event{
			Type:        domain.EventRunToolStarted,
			UserID:      userID,
			AssistantID: assistantID,
			Data: map[string]any{
				"run_id":       runID,
				"tool_call_id": rec.ID,
				"tool_name":    rec.ToolName,
			},
		})
	}

	if tool == nil {
		finished := e.nowFunc().UTC()
		rec.Status = "failed"
		rec.OutputContent = toolErrorJSON(fmt.Errorf("unknown tool %q", rec.ToolName))
		rec.DurationMS = int(finished.Sub(started).Milliseconds())
		rec.FinishedAt = &finished
		return ToolResult{}
	}

	// Step 5a: Static Tool AVC pre-gate (centrally dispatched via PostgreSQL + Redis Pub/Sub).
	callIndex := nextCallIndex()
	forceReviewByPolicy := false
	if e.toolAVC != nil {
		avc := e.toolAVC.EvaluateTool(userID.String(), rec.ToolName, policyArgs, callIndex)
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
					"tool_name":      rec.ToolName,
					"tool_call_id":   rec.ID.String(),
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
					ResourceID:   rec.ToolName,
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
						"tool_call_id":    rec.ID,
						"tool_name":       rec.ToolName,
						"review_decision": rec.ReviewDecision,
						"review_reason":   rec.ReviewReason,
					},
				})
			}
			return ToolResult{}

		case risk.ActionRequireReview:
			forceReviewByPolicy = true
		}
	}

	// Step 5b: Route high-risk tools (or dynamically escalated tools) through Review Agent inline.
	mcpTool, mcp := tool.(*mcpDynamicTool)
	needsReview := forceReviewByPolicy ||
		tool.Spec().Risk == RiskReviewRequired ||
		(rec.ParentToolCallID != nil && mcp) ||
		(execCtx.Assistant.ToolConfig.ReviewPolicy == "strict" && rec.ToolName != "send_message")
	if needsReview {
		decision := ReviewDecision{Reason: "reviewer unavailable"}
		if e.reviewer != nil {
			review, revErr := e.reviewer.ReviewToolCall(ctx, ReviewRequest{
				UserID:      userID,
				AssistantID: assistantID,
				RecentGoal:  recentGoal,
				ToolName:    rec.ToolName,
				Arguments:   string(rec.Arguments),
			})
			decision = review
			if revErr != nil {
				decision = ReviewDecision{Reason: fmt.Sprintf("reviewer error: %v", revErr)}
			}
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
				"tool_name":           rec.ToolName,
				"tool_call_id":        rec.ID.String(),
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
				ResourceID:   rec.ToolName,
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
					"tool_call_id":    rec.ID,
					"tool_name":       rec.ToolName,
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
			return ToolResult{}
		}
	}

	var execRes ToolResult
	execErr := ctx.Err()
	if execErr == nil && validate {
		execErr = validateToolArguments(tool.Spec(), rec.Arguments)
	}
	if execErr == nil {
		current, err := e.chat.GetAssistant(ctx, userID, assistantID)
		execErr = err
		if err == nil && mcp && !slices.Contains(current.ToolConfig.MCPIDs, mcpTool.srv.ID) {
			execErr = fmt.Errorf("MCP tool is no longer enabled for this assistant")
		}
		if err == nil && rec.ParentToolCallID != nil {
			if (rec.ToolName == "web_search" || rec.ToolName == "web_extract") && !current.ToolConfig.TavilyEnabled {
				execErr = fmt.Errorf("Tavily is no longer enabled for this assistant")
			}
			if current.ToolConfig.ReviewPolicy == "strict" && rec.ToolName != "send_message" && rec.ReviewDecision != "allow" {
				execErr = fmt.Errorf("tool review policy changed during execution")
			}
		}
	}
	attempted := execErr == nil
	if attempted {
		execRes, execErr = tool.Execute(ctx, execCtx, rec.Arguments)
	}

	finished := e.nowFunc().UTC()
	rec.DurationMS = int(finished.Sub(started).Milliseconds())
	rec.FinishedAt = &finished
	rec.SentMessageID = execRes.SentMessageID
	if execErr != nil {
		rec.Status = "failed"
		rec.OutputContent = toolErrorJSON(execErr)
	} else if execRes.IsError {
		rec.Status = "failed"
		rec.OutputContent = execRes.Output
	} else {
		rec.Status = "succeeded"
		rec.OutputContent = execRes.Output
	}
	if validate && attempted && ctx.Err() != nil && rec.Status == "failed" {
		rec.Status = "outcome_unknown"
	}

	if e.realtime != nil {
		_ = e.realtime.PublishEvent(ctx, domain.Event{
			Type:        domain.EventRunToolFinished,
			UserID:      userID,
			AssistantID: assistantID,
			Data: map[string]any{
				"run_id":          runID,
				"tool_call_id":    rec.ID,
				"tool_name":       rec.ToolName,
				"status":          rec.Status,
				"duration_ms":     rec.DurationMS,
				"sent_message_id": rec.SentMessageID,
			},
		})
	}

	return execRes
}

func (e *Engine) hasPendingSandboxActivity(ctx context.Context, userID, runID uuid.UUID) bool {
	if e.store == nil || runID == uuid.Nil {
		return false
	}
	trace, err := e.store.GetRunTrace(ctx, userID, runID)
	if err != nil {
		return false
	}
	return hasPendingSandboxToolCalls(trace.ToolCalls)
}

func hasPendingSandboxToolCalls(calls []ToolCallRecord) bool {
	pending := false
	for _, tc := range calls {
		if tc.Status != "succeeded" {
			continue
		}
		if strings.HasPrefix(tc.ToolName, "sandbox_") {
			pending = true
		} else if tc.ToolName == "send_message" {
			pending = false
		}
	}
	return pending
}

func toolErrorJSON(err error) string {
	data, _ := json.Marshal(map[string]string{"error": err.Error()})
	return string(data)
}
