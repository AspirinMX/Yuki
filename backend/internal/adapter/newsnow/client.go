package newsnow

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AspirinMX/yuki/internal/core/proactive"
)

// ByteCache abstracts Redis shared caching so all users share one NewsNow fetch per source TTL.
type ByteCache interface {
	GetCachedBytes(ctx context.Context, key string) ([]byte, bool, error)
	SetCachedBytes(ctx context.Context, key string, data []byte, ttl time.Duration) error
}

// Config configures the self-hosted NewsNow HTTP adapter.
type Config struct {
	BaseURL  string
	CacheTTL time.Duration
	Timeout  time.Duration
}

// Client implements proactive.NewsFetcher against a self-hosted NewsNow container (GET /api/s?id=...)
// with Redis shared source caching so thousands of users share one upstream scrape.
type Client struct {
	baseURL    string
	cacheTTL   time.Duration
	cache      ByteCache
	httpClient *http.Client
}

// NewClient constructs a NewsNow client.
func NewClient(cfg Config, cache ByteCache) *Client {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = "http://localhost:4444"
	}
	ttl := cfg.CacheTTL
	if ttl <= 0 {
		ttl = 20 * time.Minute
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	return &Client{
		baseURL:  base,
		cacheTTL: ttl,
		cache:    cache,
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

func sourceCacheKey(sourceID string) string {
	return "cache:newsnow:source:" + strings.ToLower(strings.TrimSpace(sourceID))
}

type apiResponse struct {
	Status string       `json:"status"`
	ID     string       `json:"id"`
	Source string       `json:"source"`
	Items  []apiRawItem `json:"items"`
}

type apiRawItem struct {
	ID        any    `json:"id"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	MobileURL string `json:"mobileUrl"`
	PubDate   any    `json:"pubDate"`
}

// FetchSource fetches hot items for one NewsNow source ID, serving from shared Redis cache when fresh.
func (c *Client) FetchSource(ctx context.Context, sourceID string) ([]proactive.NewsItem, error) {
	sid := strings.ToLower(strings.TrimSpace(sourceID))
	if sid == "" {
		return nil, fmt.Errorf("newsnow source id is required")
	}

	cacheKey := sourceCacheKey(sid)
	if c.cache != nil {
		if raw, hit, err := c.cache.GetCachedBytes(ctx, cacheKey); err == nil && hit && len(raw) > 0 {
			var cached []proactive.NewsItem
			if uErr := json.Unmarshal(raw, &cached); uErr == nil {
				return cached, nil
			}
		}
	}

	endpoint := fmt.Sprintf("%s/api/s?id=%s", c.baseURL, url.QueryEscape(sid))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build newsnow request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Yuki-Backend/1.0")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("newsnow request %s: %w", sid, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("read newsnow response %s: %w", sid, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("newsnow %s status %d: %s", sid, resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed apiResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode newsnow response %s: %w", sid, err)
	}

	displayName := proactive.SourceDisplayName(sid)
	items := make([]proactive.NewsItem, 0, len(parsed.Items))
	for _, raw := range parsed.Items {
		title := strings.TrimSpace(raw.Title)
		link := strings.TrimSpace(raw.URL)
		mobileLink := strings.TrimSpace(raw.MobileURL)
		if title == "" || (link == "" && mobileLink == "") {
			continue
		}
		if link == "" {
			link = mobileLink
		}
		itemID := stringifyID(raw.ID)
		if itemID == "" {
			itemID = link
		}
		items = append(items, proactive.NewsItem{
			ID:          sid + ":" + itemID,
			SourceID:    sid,
			SourceName:  displayName,
			Title:       title,
			URL:         link,
			MobileURL:   mobileLink,
			PublishedAt: parseFlexibleTime(raw.PubDate),
		})
	}

	if c.cache != nil && len(items) > 0 {
		if encoded, err := json.Marshal(items); err == nil {
			_ = c.cache.SetCachedBytes(ctx, cacheKey, encoded, c.cacheTTL)
		}
	}

	return items, nil
}

func stringifyID(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case float64:
		return strconv.FormatInt(int64(val), 10)
	case int64:
		return strconv.FormatInt(val, 10)
	case int:
		return strconv.Itoa(val)
	default:
		return ""
	}
}

func parseFlexibleTime(v any) time.Time {
	switch val := v.(type) {
	case string:
		s := strings.TrimSpace(val)
		if s == "" {
			return time.Time{}
		}
		if ts, err := time.Parse(time.RFC3339, s); err == nil {
			return ts.UTC()
		}
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return unixAuto(n)
		}
	case float64:
		if val > 0 {
			return unixAuto(int64(val))
		}
	}
	return time.Time{}
}

func unixAuto(n int64) time.Time {
	if n > 1_000_000_000_000 {
		return time.UnixMilli(n).UTC()
	}
	if n > 1_000_000_000 {
		return time.Unix(n, 0).UTC()
	}
	return time.Time{}
}
