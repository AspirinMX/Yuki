package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
)

// WebSearchPort decouples core/agent/tools from adapter/tavily (preserving core layer purity).
type WebSearchPort interface {
	SearchJSON(ctx context.Context, rawArgs json.RawMessage) (string, error)
	ExtractJSON(ctx context.Context, rawArgs json.RawMessage) (string, error)
}

// NewTavilyTools builds the web_search and web_extract tools backed by WebSearchPort.
func NewTavilyTools(port WebSearchPort) []agent.Tool {
	return NewTavilyToolsWithArchive(port, nil)
}

// NewTavilyToolsWithArchive enables web_extract(save_to_archive=true) to persist web snapshots into L3 archive.
func NewTavilyToolsWithArchive(port WebSearchPort, ar agent.ArchiveMemoryService) []agent.Tool {
	return []agent.Tool{
		&webSearchTool{port: port},
		&webExtractTool{port: port, archive: ar},
	}
}

type webSearchTool struct {
	port WebSearchPort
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
	out, err := t.port.SearchJSON(ctx, rawArgs)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	return agent.ToolResult{Output: out}, nil
}

type webExtractTool struct {
	port    WebSearchPort
	archive agent.ArchiveMemoryService
}

func (t *webExtractTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "web_extract",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "tavily",
		Description: "Extract clean readable content from 1 to 5 specific web page URLs using Tavily Extract. " +
			"Set save_to_archive=true to also persist extracted pages into the L3 archive knowledge base.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"urls": {"type": "array", "items": {"type": "string"}, "minItems": 1, "maxItems": 5},
				"extract_depth": {"type": "string", "enum": ["basic", "advanced"]},
				"save_to_archive": {"type": "boolean", "description": "Persist extracted web snapshots into L3 archive"}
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
	var meta struct {
		URLs          []string `json:"urls"`
		ExtractDepth  string   `json:"extract_depth"`
		SaveToArchive bool     `json:"save_to_archive"`
	}
	_ = json.Unmarshal(rawArgs, &meta)

	// Strip save_to_archive before forwarding to Tavily upstream API.
	cleanReq, _ := json.Marshal(map[string]any{
		"urls":          meta.URLs,
		"extract_depth": meta.ExtractDepth,
	})
	out, err := t.port.ExtractJSON(ctx, cleanReq)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}

	if meta.SaveToArchive && t.archive != nil {
		var parsed struct {
			Results []struct {
				URL        string `json:"url"`
				Title      string `json:"title"`
				RawContent string `json:"raw_content"`
				Content    string `json:"content"`
			} `json:"results"`
		}
		if json.Unmarshal([]byte(out), &parsed) == nil {
			for _, r := range parsed.Results {
				body := strings.TrimSpace(r.RawContent)
				if body == "" {
					body = strings.TrimSpace(r.Content)
				}
				if body == "" {
					continue
				}
				title := strings.TrimSpace(r.Title)
				if title == "" {
					title = r.URL
				}
				_, _ = t.archive.IngestTextDocument(ctx, archive.IngestTextInput{
					UserID:      execCtx.UserID,
					AssistantID: execCtx.AssistantID,
					Scope:       archive.ScopeAssistant,
					SourceType:  archive.SourceWebSnapshot,
					Title:       title,
					SourceURL:   r.URL,
					Content:     body,
				})
			}
		}
	}
	return agent.ToolResult{Output: out}, nil
}
