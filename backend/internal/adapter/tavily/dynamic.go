package tavily

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/AspirinMX/yuki/pkg/crypto"
)

// ConfigResolver resolves live Tavily credentials and cache parameters from Admin-configured providers.
type ConfigResolver func(ctx context.Context) (Config, error)

// DynamicClient wraps Tavily Search & Extract calls with live provider resolution so changes made
// in the Admin Console take effect across api and worker without restarting services.
type DynamicClient struct {
	resolve ConfigResolver
	cache   ByteCache

	mu      sync.RWMutex
	clients map[string]*Client
}

// NewDynamicClient constructs a dynamically-configured Tavily adapter.
func NewDynamicClient(resolve ConfigResolver, cache ByteCache) *DynamicClient {
	return &DynamicClient{
		resolve: resolve,
		cache:   cache,
		clients: make(map[string]*Client),
	}
}

func (d *DynamicClient) resolveClient(ctx context.Context) (*Client, error) {
	if d == nil || d.resolve == nil {
		return nil, fmt.Errorf("tavily search resolver is not configured")
	}
	cfg, err := d.resolve(ctx)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = "https://api.tavily.com"
	}
	key := strings.TrimSpace(cfg.APIKey)
	ttl := cfg.CacheTTL
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	cacheKey := fmt.Sprintf("%s|%s|%d|%d", base, crypto.SHA256Hex([]byte(key)), int(ttl.Seconds()), int(timeout.Seconds()))

	d.mu.RLock()
	if cl, ok := d.clients[cacheKey]; ok {
		d.mu.RUnlock()
		return cl, nil
	}
	d.mu.RUnlock()

	cl := NewClient(Config{
		APIKey:   key,
		BaseURL:  base,
		CacheTTL: ttl,
		Timeout:  timeout,
	}, d.cache)

	d.mu.Lock()
	if len(d.clients) >= 16 {
		clear(d.clients)
	}
	d.clients[cacheKey] = cl
	d.mu.Unlock()
	return cl, nil
}

func (d *DynamicClient) Search(ctx context.Context, req SearchRequest) (SearchResponse, error) {
	cl, err := d.resolveClient(ctx)
	if err != nil {
		return SearchResponse{}, err
	}
	return cl.Search(ctx, req)
}

func (d *DynamicClient) Extract(ctx context.Context, req ExtractRequest) (ExtractResponse, error) {
	cl, err := d.resolveClient(ctx)
	if err != nil {
		return ExtractResponse{}, err
	}
	return cl.Extract(ctx, req)
}

// SearchJSON implements core/agent/tools.WebSearchPort.
func (d *DynamicClient) SearchJSON(ctx context.Context, rawArgs json.RawMessage) (string, error) {
	cl, err := d.resolveClient(ctx)
	if err != nil {
		return "", err
	}
	return cl.SearchJSON(ctx, rawArgs)
}

// ExtractJSON implements core/agent/tools.WebSearchPort.
func (d *DynamicClient) ExtractJSON(ctx context.Context, rawArgs json.RawMessage) (string, error) {
	cl, err := d.resolveClient(ctx)
	if err != nil {
		return "", err
	}
	return cl.ExtractJSON(ctx, rawArgs)
}

// ProbeTavily issues a minimal search probe (max_results=1, uncached) to verify Tavily credentials.
func ProbeTavily(ctx context.Context, baseURL, apiKey string, timeout time.Duration) (ok bool, latencyMS int64, message string) {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	cl := NewClient(Config{
		APIKey:  apiKey,
		BaseURL: baseURL,
		Timeout: timeout,
	}, nil)
	start := time.Now()
	_, err := cl.Search(ctx, SearchRequest{
		Query:       "ping",
		SearchDepth: "basic",
		MaxResults:  1,
	})
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return false, latency, err.Error()
	}
	if isMCPEndpoint(baseURL) {
		return true, latency, "MCP connection verified"
	}
	return true, latency, "connection verified"
}
