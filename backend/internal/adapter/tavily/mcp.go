package tavily

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	adaptermcp "github.com/AspirinMX/yuki/internal/adapter/mcp"
)

// isMCPEndpoint reports whether baseURL points to a Tavily Streamable HTTP MCP endpoint
// (e.g., https://mcp.tavily.com/mcp or any URL whose host starts with "mcp." or path contains "/mcp").
func isMCPEndpoint(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if strings.HasPrefix(host, "mcp.") {
		return true
	}
	path := strings.ToLower(strings.Trim(u.Path, "/"))
	if path == "mcp" || strings.HasPrefix(path, "mcp/") || strings.HasSuffix(path, "/mcp") || strings.Contains(path, "/mcp/") {
		return true
	}
	return false
}

type bearerRoundTripper struct {
	base   http.RoundTripper
	apiKey string
}

func (b *bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	if b.apiKey != "" && cloned.Header.Get("Authorization") == "" {
		cloned.Header.Set("Authorization", "Bearer "+b.apiKey)
	}
	base := b.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(cloned)
}

func (c *Client) callMCPTool(ctx context.Context, candidates []string, args map[string]any) (string, error) {
	endpoint, err := url.Parse(c.baseURL)
	if err != nil {
		return "", fmt.Errorf("invalid Tavily MCP endpoint: %w", err)
	}
	hc := adaptermcp.NewHTTPClient(endpoint, c.httpClient.Timeout, &bearerRoundTripper{
		base:   http.DefaultTransport,
		apiKey: c.apiKey,
	})

	sdkClient := mcpsdk.NewClient(&mcpsdk.Implementation{
		Name:    "yuki-tavily-mcp-client",
		Version: "1.0.0",
	}, nil)

	transport := &mcpsdk.StreamableClientTransport{
		Endpoint:             c.baseURL,
		HTTPClient:           hc,
		DisableStandaloneSSE: true,
		MaxRetries:           1,
	}

	session, err := sdkClient.Connect(ctx, transport, nil)
	if err != nil {
		return "", fmt.Errorf("tavily mcp connect failed: %w", err)
	}
	defer session.Close()

	listed, err := session.ListTools(ctx, &mcpsdk.ListToolsParams{})
	if err != nil {
		return "", fmt.Errorf("tavily mcp tools/list failed: %w", err)
	}

	toolName := resolveMCPToolName(listed.Tools, candidates)
	if toolName == "" {
		available := make([]string, 0, len(listed.Tools))
		for _, t := range listed.Tools {
			available = append(available, t.Name)
		}
		return "", fmt.Errorf("tavily mcp server did not expose %v (available: %v)", candidates, available)
	}

	res, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      toolName,
		Arguments: args,
	})
	if err != nil {
		return "", fmt.Errorf("tavily mcp tools/call %s failed: %w", toolName, err)
	}

	payload := extractMCPResultText(res)
	if res.IsError {
		msg := strings.TrimSpace(payload)
		if msg == "" {
			msg = "upstream returned MCP tool error"
		}
		return "", fmt.Errorf("tavily mcp %s error: %s", toolName, msg)
	}
	return payload, nil
}

func resolveMCPToolName(tools []*mcpsdk.Tool, candidates []string) string {
	byLower := make(map[string]string, len(tools))
	for _, t := range tools {
		byLower[strings.ToLower(t.Name)] = t.Name
	}
	for _, want := range candidates {
		if actual, ok := byLower[strings.ToLower(want)]; ok {
			return actual
		}
	}
	return ""
}

func extractMCPResultText(res *mcpsdk.CallToolResult) string {
	if res == nil {
		return ""
	}
	if res.StructuredContent != nil {
		if b, err := json.Marshal(res.StructuredContent); err == nil && len(b) > 0 {
			return string(b)
		}
	}
	var texts []string
	for _, item := range res.Content {
		if tc, ok := item.(*mcpsdk.TextContent); ok && tc.Text != "" {
			texts = append(texts, tc.Text)
		} else if b, err := json.Marshal(item); err == nil && len(b) > 0 {
			texts = append(texts, string(b))
		}
	}
	return strings.Join(texts, "\n")
}

func (c *Client) searchViaMCP(ctx context.Context, req SearchRequest) (SearchResponse, error) {
	args := map[string]any{
		"query":          req.Query,
		"search_depth":   req.SearchDepth,
		"max_results":    req.MaxResults,
		"include_images": req.IncludeImages,
	}
	if req.Topic != "" {
		args["topic"] = req.Topic
	}
	if req.TimeRange != "" {
		args["time_range"] = req.TimeRange
	}
	if len(req.IncludeDomains) > 0 {
		args["include_domains"] = req.IncludeDomains
	}
	if len(req.ExcludeDomains) > 0 {
		args["exclude_domains"] = req.ExcludeDomains
	}

	rawText, err := c.callMCPTool(ctx, []string{"tavily_search", "tavily-search", "search"}, args)
	if err != nil {
		return SearchResponse{}, err
	}

	var parsed struct {
		Query   string         `json:"query"`
		Answer  string         `json:"answer"`
		Results []SearchResult `json:"results"`
		Images  []any          `json:"images"`
	}
	if err := json.Unmarshal([]byte(rawText), &parsed); err != nil {
		// Some Tavily MCP versions format results as human-readable text rather than JSON.
		return SearchResponse{
			Query:   req.Query,
			Answer:  trimRunes(strings.TrimSpace(rawText), 2400),
			Results: []SearchResult{},
		}, nil
	}

	out := SearchResponse{
		Query:   parsed.Query,
		Answer:  trimRunes(parsed.Answer, 1200),
		Results: make([]SearchResult, 0, len(parsed.Results)),
	}
	if out.Query == "" {
		out.Query = req.Query
	}
	for _, item := range parsed.Results {
		item.Content = trimRunes(item.Content, 1200)
		out.Results = append(out.Results, item)
	}
	for _, img := range parsed.Images {
		switch v := img.(type) {
		case string:
			out.Images = append(out.Images, v)
		case map[string]any:
			if u, ok := v["url"].(string); ok && u != "" {
				out.Images = append(out.Images, u)
			}
		}
	}
	return out, nil
}

func (c *Client) extractViaMCP(ctx context.Context, req ExtractRequest) (ExtractResponse, error) {
	args := map[string]any{
		"urls":          req.URLs,
		"extract_depth": req.ExtractDepth,
	}

	rawText, err := c.callMCPTool(ctx, []string{"tavily_extract", "tavily-extract", "extract"}, args)
	if err != nil {
		return ExtractResponse{}, err
	}

	var out ExtractResponse
	if err := json.Unmarshal([]byte(rawText), &out); err != nil {
		firstURL := ""
		if len(req.URLs) > 0 {
			firstURL = req.URLs[0]
		}
		return ExtractResponse{
			Results: []ExtractResult{
				{
					URL:        firstURL,
					RawContent: trimRunes(strings.TrimSpace(rawText), 8000),
				},
			},
		}, nil
	}
	for i := range out.Results {
		out.Results[i].RawContent = trimRunes(out.Results[i].RawContent, 8000)
	}
	return out, nil
}
