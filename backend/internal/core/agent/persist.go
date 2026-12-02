package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/pkg/tokens"
)

// persistStep executes Step 6 of the Codex-style 6-step Agent Loop:
// atomically persists system_reminders, tool_calls, and ordered context_items
// (including verbatim reasoning encrypted_content and internal assistant_message).
func (e *Engine) persistStep(
	ctx context.Context,
	assembled AssembledContext,
	runID uuid.UUID,
	stepNo int,
	softWarnedAt *int,
	rem ReminderBuildResult,
	execRes stepExecutionResult,
) error {
	now := e.nowFunc().UTC()
	userID := assembled.Assistant.UserID
	assistantID := assembled.Assistant.ID
	rID := runID

	contextItems := make([]ContextItem, 0, len(rem.UserMessageItems)+len(execRes.Response.OutputItems)+len(execRes.ToolOutputs)+1)

	// 1. Newly arrived user messages (stored with lightweight media asset refs, never giant Base64 blobs).
	contextItems = append(contextItems, rem.UserMessageItems...)

	// 2. First-class system_reminder item (verbatim rendered text for byte-exact KV cache replay).
	if rem.ReminderRecord != nil && rem.ReminderLLMItem != nil {
		payload, err := mustMarshalJSON(*rem.ReminderLLMItem)
		if err != nil {
			return fmt.Errorf("marshal reminder payload: %w", err)
		}
		remID := rem.ReminderRecord.ID
		revVal := rem.WorkingRevTo
		contextItems = append(contextItems, ContextItem{
			UserID:             userID,
			AssistantID:        assistantID,
			RunID:              &rID,
			Epoch:              assembled.Epoch,
			StepNo:             stepNo,
			ItemType:           "system_reminder",
			RefReminderID:      &remID,
			Payload:            payload,
			WorkingRevInjected: &revVal,
			TokenCount:         tokens.EstimateText(rem.ReminderRecord.RenderedContent),
			CreatedAt:          now,
		})
	}

	// 3. Model output items in exact chronological order:
	//    - reasoning (with full encrypted_content — Invariant #5)
	//    - assistant_message (internal-only, NOT pushed to user chat timeline — Invariant #6)
	//    - function_call (linked to first-class tool_calls row — Invariant #7)
	for _, outItem := range execRes.Response.OutputItems {
		payload, err := mustMarshalJSON(outItem)
		if err != nil {
			return fmt.Errorf("marshal output item: %w", err)
		}
		itemType := outItem.Type
		if itemType == "message" {
			itemType = "assistant_message"
		}
		var refTC *uuid.UUID
		if outItem.Type == "function_call" {
			cid := outItem.CallID
			if cid == "" {
				cid = outItem.ID
			}
			if idVal, ok := execRes.ToolCallByID[cid]; ok {
				idCopy := idVal
				refTC = &idCopy
			}
		}
		contextItems = append(contextItems, ContextItem{
			UserID:        userID,
			AssistantID:   assistantID,
			RunID:         &rID,
			Epoch:         assembled.Epoch,
			StepNo:        stepNo,
			ItemType:      itemType,
			ModelName:     assembled.Assistant.ModelName,
			RefToolCallID: refTC,
			Payload:       payload,
			TokenCount:    estimateItemTokens(outItem),
			CreatedAt:     now,
		})
	}

	// 4. function_call_output items matching tool execution order.
	for _, outItem := range execRes.ToolOutputs {
		payload, err := mustMarshalJSON(outItem)
		if err != nil {
			return fmt.Errorf("marshal tool output item: %w", err)
		}
		var refTC *uuid.UUID
		if idVal, ok := execRes.ToolCallByID[outItem.CallID]; ok {
			idCopy := idVal
			refTC = &idCopy
		}
		contextItems = append(contextItems, ContextItem{
			UserID:        userID,
			AssistantID:   assistantID,
			RunID:         &rID,
			Epoch:         assembled.Epoch,
			StepNo:        stepNo,
			ItemType:      "function_call_output",
			RefToolCallID: refTC,
			Payload:       payload,
			TokenCount:    tokens.EstimateText(outItem.Output),
			CreatedAt:     now,
		})
	}

	// 5. Phase 2 media_inspect assets: store ONLY lightweight asset_id refs in context_items so the
	//    next Step 1 hydrates them from RustFS into strict Base64 Data URIs (Platform Invariant #3).
	for _, ref := range execRes.InspectAssets {
		aID := ref.AssetID
		part := ContentPart{
			AssetID:  &aID,
			MimeType: ref.MimeType,
			Filename: ref.Filename,
		}
		if strings.HasPrefix(strings.ToLower(ref.MimeType), "image/") {
			part.Type = "input_image"
			part.Detail = "auto"
		} else {
			part.Type = "input_file"
		}
		msgItem := LLMInputItem{
			Type: "message",
			Role: "user",
			Content: []ContentPart{
				{Type: "input_text", Text: fmt.Sprintf("[Requested Media Inspection: %s (%s)]", ref.Filename, ref.MimeType)},
				part,
			},
		}
		payload, err := mustMarshalJSON(msgItem)
		if err != nil {
			return fmt.Errorf("marshal media_inspect item: %w", err)
		}
		contextItems = append(contextItems, ContextItem{
			UserID:      userID,
			AssistantID: assistantID,
			RunID:       &rID,
			Epoch:       assembled.Epoch,
			StepNo:      stepNo,
			ItemType:    "user_message",
			Payload:     payload,
			TokenCount:  1500,
			CreatedAt:   now,
		})
	}

	return e.store.PersistStep(ctx, PersistStepBatch{
		RunID:        runID,
		StepNo:       stepNo,
		SoftWarnedAt: softWarnedAt,
		Usage:        execRes.Response.Usage,
		Reminder:     rem.ReminderRecord,
		ToolCalls:    execRes.ToolCalls,
		ContextItems: contextItems,
	})
}
