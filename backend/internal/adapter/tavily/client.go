package tavily

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/AspirinMX/yuki/pkg/crypto"
)

// ByteCache abstracts short-lived Redis caching for Tavily search results.
type ByteCache interface {
	GetCachedBytes(ctx context.Context, key string) ([]byte, bool, error)
	SetCachedBytes(ctx context.Context, key string, data []byte, ttl time.Duration) error
}

// Config configures the Tavily Search & Extract client.
type Config struct {
	APIKey   string
	BaseURL  string
	CacheTTL time.Duration
	Timeout  time.Duration
}

// Client calls Tavily REST APIs with optional Redis caching and content trimming.
type Client struct {
	apiKey     string
	baseURL    string
	cacheTTL   time.Duration
	cache      ByteCache
	httpClient *http.Client
}

// NewClient creates a Tavily Search/Extract adapter.
func NewClient(cfg Config, cache ByteCache) *Client {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = "https://api.tavily.com"
	}
	ttl := cfg.CacheTTL
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{
		apiKey:   strings.TrimSpace(cfg.APIKey),
		baseURL:  base,
		cacheTTL: ttl,
		cache:    cache,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

type SearchRequest struct {
	Query          string   `json:"query"`
	SearchDepth    string   `json:"search_depth,omitempty"` // basic | advanced
	Topic          string   `json:"topic,omitempty"`        // general | news | finance
	TimeRange      string   `json:"time_range,omitempty"`   // day | week | month | year
	MaxResults     int      `json:"max_results,omitempty"`
	IncludeDomains []string `json:"include_domains,omitempty"`
	ExcludeDomains []string `json:"exclude_domains,omitempty"`
	IncludeImages  bool     `json:"include_images,omitempty"`
	IncludeAnswer  bool     `json:"include_answer,omitempty"`
}

type SearchResult struct {
	Title         string  `json:"title"`
	URL           string  `json:"url"`
	Content       string  `json:"content"`
	Score         float64 `json:"score"`
	PublishedDate string  `json:"published_date,omitempty"`
}

type SearchResponse struct {
	Query   string         `json:"query"`
	Answer  string         `json:"answer,omitempty"`
	Results []SearchResult `json:"results"`
	Images  []string       `json:"images,omitempty"`
	Cached  bool           `json:"cached,omitempty"`
}

type ExtractRequest struct {
	URLs         []string `json:"urls"`
	ExtractDepth string   `json:"extract_depth,omitempty"` // basic | advanced
}

type ExtractResult struct {
	URL        string `json:"url"`
	RawContent string `json:"raw_content"`
}

type ExtractResponse struct {
	Results       []ExtractResult `json:"results"`
	FailedResults []any           `json:"failed_results,omitempty"`
	Cached        bool            `json:"cached,omitempty"`
}

func (c *Client) Search(ctx context.Context, req SearchRequest) (SearchResponse, error) {
	req.Query = strings.TrimSpace(req.Query)
	if req.Query == "" {
		return SearchResponse{}, fmt.Errorf("tavily search query is required")
	}
	if req.MaxResults <= 0 {
		req.MaxResults = 5
	}
	if req.MaxResults > 10 {
		req.MaxResults = 10
	}
	if req.SearchDepth == "" {
		req.SearchDepth = "basic"
	}

	reqJSON, _ := json.Marshal(req)
	cacheKey := "cache:tavily:search:" + crypto.SHA256Hex(reqJSON)
	if c.cache != nil {
		if raw, hit, err := c.cache.GetCachedBytes(ctx, cacheKey); err == nil && hit {
			var cached SearchResponse
			if json.Unmarshal(raw, &cached) == nil {
				cached.Cached = true
				return cached, nil
			}
		}
	}

	if isMCPEndpoint(c.baseURL) {
		out, err := c.searchViaMCP(ctx, req)
		if err != nil {
			return SearchResponse{}, err
		}
		if c.cache != nil {
			if b, err := json.Marshal(out); err == nil {
				_ = c.cache.SetCachedBytes(ctx, cacheKey, b, c.cacheTTL)
			}
		}
		return out, nil
	}

	bodyMap := map[string]any{
		"api_key":        c.apiKey,
		"query":          req.Query,
		"search_depth":   req.SearchDepth,
		"max_results":    req.MaxResults,
		"include_images": req.IncludeImages,
		"include_answer": req.IncludeAnswer,
	}
	if req.Topic != "" {
		bodyMap["topic"] = req.Topic
	}
	if req.TimeRange != "" {
		bodyMap["time_range"] = req.TimeRange
	}
	if len(req.IncludeDomains) > 0 {
		bodyMap["include_domains"] = req.IncludeDomains
	}
	if len(req.ExcludeDomains) > 0 {
		bodyMap["exclude_domains"] = req.ExcludeDomains
	}

	rawResp, err := c.postJSON(ctx, "/search", bodyMap)
	if err != nil {
		return SearchResponse{}, err
	}

	var parsed struct {
		Query   string         `json:"query"`
		Answer  string         `json:"answer"`
		Results []SearchResult `json:"results"`
		Images  []any          `json:"images"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return SearchResponse{}, fmt.Errorf("decode tavily search response: %w", err)
	}

	out := SearchResponse{
		Query:   parsed.Query,
		Answer:  trimRunes(parsed.Answer, 1200),
		Results: make([]SearchResult, 0, len(parsed.Results)),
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

	if c.cache != nil {
		if b, err := json.Marshal(out); err == nil {
			_ = c.cache.SetCachedBytes(ctx, cacheKey, b, c.cacheTTL)
		}
	}
	return out, nil
}

func (c *Client) Extract(ctx context.Context, req ExtractRequest) (ExtractResponse, error) {
	if len(req.URLs) == 0 {
		return ExtractResponse{}, fmt.Errorf("at least one url is required")
	}
	if len(req.URLs) > 5 {
		req.URLs = req.URLs[:5]
	}
	if req.ExtractDepth == "" {
		req.ExtractDepth = "basic"
	}

	reqJSON, _ := json.Marshal(req)
	cacheKey := "cache:tavily:extract:" + crypto.SHA256Hex(reqJSON)
	if c.cache != nil {
		if raw, hit, err := c.cache.GetCachedBytes(ctx, cacheKey); err == nil && hit {
			var cached ExtractResponse
			if json.Unmarshal(raw, &cached) == nil {
				cached.Cached = true
				return cached, nil
			}
		}
	}

	if isMCPEndpoint(c.baseURL) {
		out, err := c.extractViaMCP(ctx, req)
		if err != nil {
			return ExtractResponse{}, err
		}
		if c.cache != nil {
			if b, err := json.Marshal(out); err == nil {
				_ = c.cache.SetCachedBytes(ctx, cacheKey, b, c.cacheTTL)
			}
		}
		return out, nil
	}

	bodyMap := map[string]any{
		"api_key":       c.apiKey,
		"urls":          req.URLs,
		"extract_depth": req.ExtractDepth,
	}
	rawResp, err := c.postJSON(ctx, "/extract", bodyMap)
	if err != nil {
		return ExtractResponse{}, err
	}

	var out ExtractResponse
	if err := json.Unmarshal(rawResp, &out); err != nil {
		return ExtractResponse{}, fmt.Errorf("decode tavily extract response: %w", err)
	}
	for i := range out.Results {
		out.Results[i].RawContent = trimRunes(out.Results[i].RawContent, 8000)
	}

	if c.cache != nil {
		if b, err := json.Marshal(out); err == nil {
			_ = c.cache.SetCachedBytes(ctx, cacheKey, b, c.cacheTTL)
		}
	}
	return out, nil
}

func (c *Client) postJSON(ctx context.Context, path string, body any) ([]byte, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tavily %s request failed: %w", path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("tavily %s status %d: %s", path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, nil
}

func trimRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "...(truncated)"
}

// SearchJSON implements core/agent/tools.WebSearchPort.
func (c *Client) SearchJSON(ctx context.Context, rawArgs json.RawMessage) (string, error) {
	var req SearchRequest
	if err := json.Unmarshal(rawArgs, &req); err != nil {
		return "", fmt.Errorf("invalid search arguments: %w", err)
	}
	res, err := c.Search(ctx, req)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(res)
	return string(b), err
}

// ExtractJSON implements core/agent/tools.WebSearchPort.
func (c *Client) ExtractJSON(ctx context.Context, rawArgs json.RawMessage) (string, error) {
	var req ExtractRequest
	if err := json.Unmarshal(rawArgs, &req); err != nil {
		return "", fmt.Errorf("invalid extract arguments: %w", err)
	}
	res, err := c.Extract(ctx, req)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(res)
	return string(b), err
}
