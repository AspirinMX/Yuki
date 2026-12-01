package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/AspirinMX/dot/internal/core/domain"
)

const reviewerSystemPrompt = `You are a strict security & safety Review Agent for a personal AI chat assistant.
Evaluate whether the proposed high-risk tool call is safe, proportional, and aligned with the user's stated goal.
Reject destructive, unauthorized, exfiltrating, or unintended external side-effect actions.
Respond with ONLY a raw JSON object (no markdown fences):
{"allow": true|false, "reason": "concise explanation"}`

// LLMReviewer implements Reviewer using a dedicated lightweight Responses API call
// (replacing human-in-the-loop approval per platform invariant #8).
type LLMReviewer struct {
	llm    LLMClient
	model  string
	effort domain.ReasoningEffort
}

// NewLLMReviewer creates a Review Agent backed by LLMClient.
func NewLLMReviewer(llm LLMClient, model string, effort domain.ReasoningEffort) *LLMReviewer {
	if model == "" {
		model = domain.DefaultModelName
	}
	if effort == "" {
		effort = domain.ReasoningLow
	}
	return &LLMReviewer{
		llm:    llm,
		model:  model,
		effort: effort,
	}
}

func (r *LLMReviewer) ReviewToolCall(ctx context.Context, req ReviewRequest) (ReviewDecision, error) {
	if r == nil || r.llm == nil {
		return ReviewDecision{Allow: false, Reason: "review agent is not configured"}, nil
	}
	prompt := fmt.Sprintf(
		"User recent goal:\n%s\n\nProposed tool call:\nTool: %s\nArguments: %s\n\nReturn JSON {\"allow\": bool, \"reason\": string}.",
		req.RecentGoal, req.ToolName, req.Arguments,
	)

	resp, err := r.llm.StreamResponse(ctx, LLMRequest{
		Model:        r.model,
		Instructions: reviewerSystemPrompt,
		Input: []LLMInputItem{
			{
				Type: "message",
				Role: "user",
				Content: []ContentPart{
					{Type: "input_text", Text: prompt},
				},
			},
		},
		MaxOutputTokens:   512,
		ReasoningEffort:   r.effort,
		PromptCacheKey:    fmt.Sprintf("u:%s:reviewer", req.UserID.String()),
		ParallelToolCalls: false,
	}, nil, nil)
	if err != nil {
		return ReviewDecision{Allow: false, Reason: fmt.Sprintf("reviewer call failed: %v", err)}, nil
	}

	raw := strings.TrimSpace(extractAssistantText(resp.OutputItems))
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)

	var decision ReviewDecision
	if err := json.Unmarshal([]byte(raw), &decision); err != nil {
		// Fail-closed if reviewer output is malformed.
		return ReviewDecision{Allow: false, Reason: "reviewer returned unparseable decision"}, nil
	}
	if strings.TrimSpace(decision.Reason) == "" {
		if decision.Allow {
			decision.Reason = "approved by review agent"
		} else {
			decision.Reason = "denied by review agent"
		}
	}
	return decision, nil
}
