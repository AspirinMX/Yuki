package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/tokens"
)

const compactSystemInstructions = `You are a precise conversation context compactor.
Summarize the conversation history so the assistant can seamlessly continue long-running work without losing critical facts.
Preserve:
1. Active user goals, requirements, and constraints
2. Decisions already made and completed actions
3. Important tool results, URLs, file names, IDs, and error findings
4. Pending tasks and unresolved questions
Keep the summary structured, dense, and factual. Do not invent facts.`

// ShouldCompact evaluates Platform Invariant #1:
// trigger self-sent synchronous Compact at 80% of max input tokens (default 1,000,000 * 0.80 = 800,000).
func ShouldCompact(estimatedTokens, maxInputTokens int, compactRatio float64) bool {
	threshold := domain.CompactThresholdTokens(maxInputTokens, compactRatio)
	return estimatedTokens >= threshold
}

// CompactContext executes Step 3 when the 80% context threshold is crossed (or when triggered manually).
// Platform Invariant #4: NEVER calls OpenAI's proprietary compact endpoint; issues a regular
// stateless POST /v1/responses request to summarize older items while preserving recent complete turns.
func (e *Engine) CompactContext(ctx context.Context, userID, assistantID uuid.UUID, assembled AssembledContext) (AssembledContext, *ContextCheckpoint, error) {
	if e.realtime != nil {
		_ = e.realtime.SetAssistantStatus(ctx, userID, assistantID, domain.StatusCompacting, "compacting context window")
	}

	// Keep the most recent ~25% of stored items (at least 0, never splitting a function_call / output pair).
	keepFrom := findSafeSplitIndex(assembled.StoredItems)
	toSummarize := assembled.StoredItems[:keepFrom]
	retained := assembled.StoredItems[keepFrom:]

	transcript := renderItemsForCompaction(assembled.Checkpoint, toSummarize)

	compactModel := e.cfg.CompactModel
	compactEffort := e.cfg.CompactReasoningEffort
	if e.cfg.CompactModelResolver != nil {
		if m, eff := e.cfg.CompactModelResolver(ctx); m != "" || eff != "" {
			if m != "" {
				compactModel = m
			}
			if eff != "" {
				compactEffort = eff
			}
		}
	}
	if compactModel == "" {
		compactModel = assembled.Assistant.ModelName
	}
	if compactEffort == "" {
		compactEffort = domain.ReasoningLow
	}

	resp, err := e.llm.StreamResponse(ctx, LLMRequest{
		Model:        compactModel,
		Instructions: compactSystemInstructions,
		Input: []LLMInputItem{
			{
				Type: "message",
				Role: "user",
				Content: []ContentPart{
					{Type: "input_text", Text: transcript},
				},
			},
		},
		MaxOutputTokens:   min(8192, assembled.Assistant.ModelConfig.MaxOutputTokens),
		ReasoningEffort:   compactEffort,
		PromptCacheKey:    fmt.Sprintf("yuki:compact:%s", assistantID.String()),
		ParallelToolCalls: false,
		AuditUserID:       userID.String(),
		AuditAssistantID:  assistantID.String(),
		BillingSource:     "compact",
	}, nil, nil)
	if err != nil {
		return AssembledContext{}, nil, fmt.Errorf("self-sent compact responses request: %w", err)
	}

	summary := extractAssistantText(resp.OutputItems)
	if strings.TrimSpace(summary) == "" {
		summary = "Previous conversation compacted."
	}

	var baselineSnapshot string
	var baselineCoreRev int64
	if e.core != nil {
		if tree, err := e.core.GetTree(ctx, userID, assistantID); err == nil {
			baselineSnapshot = e.core.RenderBaselineSnapshot(tree)
			baselineCoreRev = tree.LatestRev
		}
	}

	newEpoch := assembled.Epoch + 1
	var coversUntilItemID int64
	if len(toSummarize) > 0 {
		coversUntilItemID = toSummarize[len(toSummarize)-1].ID
	} else if assembled.Checkpoint != nil {
		coversUntilItemID = assembled.Checkpoint.CoversUntilItemID
	}

	cp := ContextCheckpoint{
		UserID:               userID,
		AssistantID:          assistantID,
		Epoch:                newEpoch,
		SummaryText:          summary,
		CoreBaselineSnapshot: baselineSnapshot,
		BaselineCoreRev:      baselineCoreRev,
		CoversUntilItemID:    coversUntilItemID,
		CoversUntilSeq:       assembled.Assistant.LastSeq,
		TokenCount:           tokens.EstimateText(summary) + tokens.EstimateText(baselineSnapshot),
		CreatedAt:            e.nowFunc().UTC(),
	}

	retainedCopy := make([]ContextItem, 0, len(retained))
	for _, it := range retained {
		cpItem := it
		cpItem.ID = 0
		cpItem.Epoch = newEpoch
		retainedCopy = append(retainedCopy, cpItem)
	}

	if err := e.store.SaveCompactCheckpoint(ctx, cp, retainedCopy); err != nil {
		return AssembledContext{}, nil, fmt.Errorf("save compact checkpoint: %w", err)
	}
	// Epoch closure is recorded transactionally; the independent Temporal
	// summary workflow is started here and reconciled by the summary runtime if
	// the start call fails.
	if e.summaryStarter != nil {
		_ = e.summaryStarter.StartEpochSummary(ctx, userID, assistantID, assembled.Epoch)
	}

	if e.realtime != nil {
		_ = e.realtime.PublishEvent(ctx, domain.Event{
			Type:        domain.EventRunCompacted,
			UserID:      userID,
			AssistantID: assistantID,
			Data: map[string]any{
				"old_epoch":         assembled.Epoch,
				"new_epoch":         newEpoch,
				"summarized_items":  len(toSummarize),
				"retained_items":    len(retainedCopy),
				"baseline_core_rev": baselineCoreRev,
			},
		})
	}

	rebuilt, err := e.AssembleContext(ctx, userID, assistantID)
	if err != nil {
		return AssembledContext{}, nil, err
	}
	return rebuilt, &cp, nil
}

// findSafeSplitIndex chooses a boundary keeping the trailing ~25% of items without ever
// splitting a function_call from its function_call_output or detaching a paired reasoning item.
func findSafeSplitIndex(items []ContextItem) int {
	n := len(items)
	if n <= 4 {
		return n
	}
	target := (n * 3) / 4
	// Walk backward until we land on a clean turn boundary (user_message or system_reminder).
	for i := target; i < n; i++ {
		if items[i].ItemType == "user_message" || items[i].ItemType == "system_reminder" {
			return i
		}
	}
	for i := target; i > 0; i-- {
		if items[i].ItemType == "user_message" || items[i].ItemType == "system_reminder" {
			return i
		}
	}
	return n
}

func renderItemsForCompaction(prev *ContextCheckpoint, items []ContextItem) string {
	var sb strings.Builder
	if prev != nil && strings.TrimSpace(prev.SummaryText) != "" {
		sb.WriteString("=== Prior Compacted Summary ===\n")
		sb.WriteString(prev.SummaryText)
		sb.WriteString("\n\n")
	}
	sb.WriteString("=== Conversation Items to Compact ===\n")
	for _, ci := range items {
		if ci.ItemType == "reasoning" {
			continue // Never feed opaque encrypted reasoning blobs into the summarizer text
		}
		var item LLMInputItem
		if err := json.Unmarshal(ci.Payload, &item); err != nil {
			continue
		}
		switch item.Type {
		case "message":
			sb.WriteString(fmt.Sprintf("[%s (%s)]: ", item.Role, ci.ItemType))
			for _, p := range item.Content {
				switch p.Type {
				case "input_text", "output_text":
					sb.WriteString(p.Text)
				case "input_image", "input_file":
					sb.WriteString("\n" + attachmentReference(p) + "\n")
				}
			}
			sb.WriteString("\n")
		case "function_call":
			sb.WriteString(fmt.Sprintf("[tool_call %s]: %s\n", item.Name, truncate(item.Arguments, 500)))
		case "function_call_output":
			sb.WriteString(fmt.Sprintf("[tool_result %s]: %s\n", item.CallID, truncate(item.Output, 500)))
		}
	}
	return sb.String()
}

func extractAssistantText(items []LLMInputItem) string {
	var parts []string
	for _, it := range items {
		if it.Type == "message" && it.Role == "assistant" {
			for _, p := range it.Content {
				if p.Type == "output_text" || p.Type == "input_text" {
					if strings.TrimSpace(p.Text) != "" {
						parts = append(parts, p.Text)
					}
				}
			}
		}
	}
	return strings.Join(parts, "\n")
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "...(truncated)"
}
