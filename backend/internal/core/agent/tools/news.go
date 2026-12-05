package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/proactive"
)

// HotNewsTool exposes Yuki's self-hosted shared NewsNow feed to agents (zero Tavily cost).
type HotNewsTool struct {
	fetcher proactive.NewsFetcher
}

// NewHotNewsTool constructs the built-in fetch_hot_news tool.
func NewHotNewsTool(fetcher proactive.NewsFetcher) *HotNewsTool {
	return &HotNewsTool{fetcher: fetcher}
}

func (t *HotNewsTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "fetch_hot_news",
		ProgramAccess: agent.ProgramRead,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description: "Fetch live trending news and hot discussions from Yuki's built-in shared NewsNow service (free, Redis-cached). " +
			"Always prefer this tool over web_search when the user asks about today's hot news, tech/finance headlines, or interesting stories.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"topic": {
					"type": "string",
					"enum": ["tech_ai", "dev_code", "digital", "finance", "social", "acg_gaming", "movies_culture", "science", "lifestyle"],
					"description": "Interest topic category to pull trending news from."
				},
				"source_id": {
					"type": "string",
					"description": "Optional specific NewsNow source ID (e.g. hackernews, 36kr, ithome, zhihu, weibo, github-trending-today)."
				},
				"limit": {
					"type": "integer",
					"minimum": 1,
					"maximum": 15,
					"description": "Maximum number of trending items to return (default 8)."
				}
			},
			"additionalProperties": false
		}`),
	}
}

func (t *HotNewsTool) Execute(ctx context.Context, _ agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	if t == nil || t.fetcher == nil {
		return agent.ToolResult{IsError: true, Output: `{"error":"newsnow feed is not configured"}`}, nil
	}

	var args struct {
		Topic    string `json:"topic"`
		SourceID string `json:"source_id"`
		Limit    int    `json:"limit"`
	}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid arguments: %v"}`, err)}, nil
		}
	}

	limit := args.Limit
	if limit <= 0 {
		limit = 8
	}
	if limit > 15 {
		limit = 15
	}

	var sources []string
	if sid := strings.ToLower(strings.TrimSpace(args.SourceID)); sid != "" {
		sources = []string{sid}
	} else if topic := strings.TrimSpace(args.Topic); topic != "" {
		sources = proactive.NewsSourcesForInterests([]string{topic})
	}
	if len(sources) == 0 {
		sources = []string{"zhihu", "36kr", "hackernews"}
	}

	seen := make(map[string]struct{})
	var items []proactive.NewsItem
	for _, src := range sources {
		fetched, err := t.fetcher.FetchSource(ctx, src)
		if err != nil {
			continue
		}
		for _, item := range fetched {
			u := item.EffectiveURL()
			if _, dup := seen[u]; dup {
				continue
			}
			seen[u] = struct{}{}
			items = append(items, item)
			if len(items) >= limit {
				break
			}
		}
		if len(items) >= limit {
			break
		}
	}

	out, _ := json.Marshal(map[string]any{
		"items": items,
	})
	return agent.ToolResult{Output: string(out)}, nil
}
