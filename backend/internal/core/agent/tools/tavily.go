package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/credit"
)

// WebSearchPort decouples core/agent/tools from adapter/tavily (preserving core layer purity).
type WebSearchPort interface {
	SearchJSON(ctx context.Context, rawArgs json.RawMessage) (string, error)
	ExtractJSON(ctx context.Context, rawArgs json.RawMessage) (string, error)
}

// NewTavilyTools builds the web_search and web_extract tools backed by WebSearchPort.
func NewTavilyTools(port WebSearchPort, credits *credit.Service) []agent.Tool {
	return []agent.Tool{
		&webSearchTool{port: port, credits: credits},
		&webExtractTool{port: port, credits: credits},
	}
}

type webSearchTool struct {
	port    WebSearchPort
	credits *credit.Service
}

func (t *webSearchTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "web_search",
		ProgramAccess: agent.ProgramRead,
		Risk:          agent.RiskSafe,
		Source:        "tavily",
		Description:   "Search the live web using Tavily Search for up-to-date information, news, documentation, or facts.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"query": {"type": "string", "description": "Search query"},
				"search_depth": {"type": "string", "enum": ["basic", "advanced"]},
				"topic": {"type": "string", "enum": ["general", "news", "finance"]},
				"time_range": {"type": "string", "enum": ["day", "week", "month", "year"]},
				"max_results": {"type": "integer", "minimum": 1, "maximum": 10},
				"include_domains": {"type": "array", "items": {"type": "string"}},
				"exclude_domains": {"type": "array", "items": {"type": "string"}},
				"include_images": {"type": "boolean"}
			},
			"required": ["query"],
			"additionalProperties": false
		}`),
	}
}

func (t *webSearchTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	if t.port == nil {
		return agent.ToolResult{IsError: true, Output: `{"error":"tavily web_search is not configured"}`}, nil
	}
	if t.credits != nil && execCtx.UserID != (uuid.UUID{}) {
		if err := t.credits.AuthorizeSearch(ctx, execCtx.UserID, "search"); err != nil {
			return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
		}
	}
	out, err := t.port.SearchJSON(ctx, rawArgs)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	chargeSearch(ctx, t.credits, execCtx, "search", 1)
	return agent.ToolResult{Output: out}, nil
}

func chargeSearch(ctx context.Context, credits *credit.Service, execCtx agent.ToolExecContext, operation string, quantity int64) {
	if credits == nil || execCtx.UserID == (uuid.UUID{}) {
		return
	}
	key := fmt.Sprintf("search:%s:%d:%s:%s", execCtx.RunID, execCtx.StepNo, execCtx.ToolCallID, operation)
	in := credit.SearchChargeInput{
		UserID:         execCtx.UserID,
		Operation:      operation,
		Quantity:       quantity,
		Billable:       true,
		IdempotencyKey: key,
	}
	if execCtx.AssistantID != (uuid.UUID{}) {
		aid := execCtx.AssistantID
		in.AssistantID = &aid
	}
	if execCtx.RunID != (uuid.UUID{}) {
		rid := execCtx.RunID
		in.RunID = &rid
	}
	if execCtx.ToolCallID != (uuid.UUID{}) {
		tid := execCtx.ToolCallID
		in.ToolCallID = &tid
	}
	_, _ = credits.ChargeSearch(ctx, in)
}

type webExtractTool struct {
	port    WebSearchPort
	credits *credit.Service
}

func (t *webExtractTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "web_extract",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "tavily",
		Description:   "Extract clean readable content from 1 to 5 specific web page URLs using Tavily Extract.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"urls": {"type": "array", "items": {"type": "string"}, "minItems": 1, "maxItems": 5},
				"extract_depth": {"type": "string", "enum": ["basic", "advanced"]}
			},
			"required": ["urls"],
			"additionalProperties": false
		}`),
	}
}

func (t *webExtractTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	if t.port == nil {
		return agent.ToolResult{IsError: true, Output: `{"error":"tavily web_extract is not configured"}`}, nil
	}
	quantity := int64(1)
	var args struct {
		URLs []string `json:"urls"`
	}
	if json.Unmarshal(rawArgs, &args) == nil && len(args.URLs) > 0 {
		quantity = int64(len(args.URLs))
	}
	if t.credits != nil && execCtx.UserID != (uuid.UUID{}) {
		if err := t.credits.AuthorizeSearch(ctx, execCtx.UserID, "extract"); err != nil {
			return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
		}
	}
	out, err := t.port.ExtractJSON(ctx, rawArgs)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	chargeSearch(ctx, t.credits, execCtx, "extract", quantity)
	return agent.ToolResult{Output: out}, nil
}
