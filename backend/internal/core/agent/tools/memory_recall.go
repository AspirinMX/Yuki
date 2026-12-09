package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/memory/summary"
	"github.com/AspirinMX/yuki/pkg/tokens"
)

const (
	maxSummaryToolTokens = 8000
	maxDetailToolTokens  = 8000
)

// NewMemoryRecallTools exposes the two L3 stages. The agent must first locate
// an epoch with summary search, then explicitly request detail for that epoch.
func NewMemoryRecallTools(svc agent.SummaryMemoryService) []agent.Tool {
	if svc == nil {
		return nil
	}
	return []agent.Tool{
		&memorySummarySearchTool{svc: svc},
		&memoryDetailSearchTool{svc: svc},
	}
}

type memorySummarySearchTool struct {
	svc agent.SummaryMemoryService
}

func (t *memorySummarySearchTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "memory_summary_search",
		ProgramAccess: agent.ProgramRead,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description: "Stage 1 of L3 recall: search work logs of closed epochs. " +
			"Returns summary_id, epoch, time range, summary preview, matched chunks, and coverage. " +
			"Use it to decide which epoch to inspect with memory_detail_search.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"query": {"type": "string", "description": "What happened or what you are looking for"},
				"time_from": {"type": "string", "description": "Optional RFC3339 lower bound on epoch time"},
				"time_to": {"type": "string", "description": "Optional RFC3339 upper bound on epoch time"},
				"limit": {"type": "integer", "minimum": 1, "maximum": 10}
			},
			"required": ["query"],
			"additionalProperties": false
		}`),
	}
}

func (t *memorySummarySearchTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Query    string `json:"query"`
		TimeFrom string `json:"time_from"`
		TimeTo   string `json:"time_to"`
		Limit    int    `json:"limit"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return toolError(fmt.Errorf("invalid args: %w", err)), nil
	}
	in := summary.SearchInput{UserID: execCtx.UserID, AssistantID: execCtx.AssistantID, Query: args.Query, Limit: args.Limit}
	if strings.TrimSpace(args.TimeFrom) != "" {
		ts, err := time.Parse(time.RFC3339, strings.TrimSpace(args.TimeFrom))
		if err != nil {
			return toolError(fmt.Errorf("invalid time_from: %w", err)), nil
		}
		in.TimeFrom = &ts
	}
	if strings.TrimSpace(args.TimeTo) != "" {
		ts, err := time.Parse(time.RFC3339, strings.TrimSpace(args.TimeTo))
		if err != nil {
			return toolError(fmt.Errorf("invalid time_to: %w", err)), nil
		}
		in.TimeTo = &ts
	}
	res, err := t.svc.SearchSummaries(ctx, in)
	if err != nil {
		return toolError(err), nil
	}
	type hitOut struct {
		SummaryID string          `json:"summary_id"`
		Epoch     int             `json:"epoch"`
		TimeFrom  string          `json:"time_from"`
		TimeTo    string          `json:"time_to"`
		Summary   string          `json:"summary"`
		Chunks    []summary.Chunk `json:"chunks"`
		Score     float64         `json:"score"`
	}
	type out struct {
		Hits      []hitOut         `json:"hits"`
		Coverage  summary.Coverage `json:"coverage"`
		Truncated bool             `json:"truncated"`
	}
	result := out{Hits: []hitOut{}, Coverage: res.Coverage}
	remaining := maxSummaryToolTokens
	for _, h := range res.Hits {
		if remaining <= 0 {
			result.Truncated = true
			break
		}
		summaryText, cut := capTokens(h.Summary.SummaryMD, min(3000, remaining))
		if cut {
			result.Truncated = true
		}
		remaining -= tokens.EstimateText(summaryText)
		chunks := make([]summary.Chunk, 0, len(h.Chunks))
		for _, c := range h.Chunks {
			if remaining <= 0 {
				result.Truncated = true
				break
			}
			body, cut := capTokens(c.ContentMD, min(800, remaining))
			if cut {
				result.Truncated = true
			}
			c.ContentMD = body
			c.ContentText = summary.StripMarkdown(body)
			chunks = append(chunks, c)
			remaining -= tokens.EstimateText(body)
		}
		result.Hits = append(result.Hits, hitOut{
			SummaryID: h.Summary.ID.String(), Epoch: h.Summary.Epoch,
			TimeFrom: h.Summary.TimeFrom.UTC().Format(time.RFC3339),
			TimeTo:   h.Summary.TimeTo.UTC().Format(time.RFC3339),
			Summary:  summaryText, Chunks: chunks, Score: h.Score,
		})
	}
	b, _ := json.Marshal(result)
	return agent.ToolResult{Output: string(b)}, nil
}

type memoryDetailSearchTool struct {
	svc agent.SummaryMemoryService
}

func (t *memoryDetailSearchTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "memory_detail_search",
		ProgramAccess: agent.ProgramRead,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description: "Stage 2 of L3 recall: search raw context items inside exactly one closed epoch. " +
			"epoch is required; there is no global or cross-epoch detail search. " +
			"Use expand=true to return full item text, or false for snippets.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"epoch": {"type": "integer", "minimum": 1, "description": "Closed epoch selected from memory_summary_search"},
				"query": {"type": "string", "description": "Keywords, error text, file name, symbol, or exact phrase"},
				"limit": {"type": "integer", "minimum": 1, "maximum": 20},
				"expand": {"type": "boolean", "description": "Return fuller source text instead of short snippets"}
			},
			"required": ["epoch", "query"],
			"additionalProperties": false
		}`),
	}
}

func (t *memoryDetailSearchTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Epoch  int    `json:"epoch"`
		Query  string `json:"query"`
		Limit  int    `json:"limit"`
		Expand bool   `json:"expand"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return toolError(fmt.Errorf("invalid args: %w", err)), nil
	}
	res, err := t.svc.SearchDetails(ctx, summary.DetailInput{
		UserID: execCtx.UserID, AssistantID: execCtx.AssistantID,
		Epoch: args.Epoch, Query: args.Query, Limit: args.Limit,
	})
	if err != nil {
		return toolError(err), nil
	}
	perItem := 800
	if args.Expand {
		perItem = 2400
	}
	remaining := maxDetailToolTokens
	truncated := false
	items := make([]summary.DetailItem, 0, len(res.Items))
	for _, item := range res.Items {
		if remaining <= 0 {
			truncated = true
			break
		}
		body, cut := capTokens(item.Content, min(perItem, remaining))
		if cut {
			truncated = true
		}
		item.Content = body
		items = append(items, item)
		remaining -= tokens.EstimateText(body)
	}
	out := map[string]any{
		"epoch": res.Epoch, "summary_id": res.SummaryID.String(),
		"items": items, "coverage": res.Coverage, "truncated": truncated,
	}
	b, _ := json.Marshal(out)
	return agent.ToolResult{Output: string(b)}, nil
}

func capTokens(text string, maxTokens int) (string, bool) {
	if maxTokens <= 0 {
		return "", strings.TrimSpace(text) != ""
	}
	if tokens.EstimateText(text) <= maxTokens {
		return text, false
	}
	runes := []rune(text)
	for len(runes) > 0 {
		runes = runes[:len(runes)*9/10]
		if tokens.EstimateText(string(runes)) <= maxTokens {
			return strings.TrimSpace(string(runes)) + "\n...[truncated]", true
		}
	}
	return "", true
}

func toolError(err error) agent.ToolResult {
	b, _ := json.Marshal(map[string]string{"error": err.Error()})
	return agent.ToolResult{IsError: true, Output: string(b)}
}
