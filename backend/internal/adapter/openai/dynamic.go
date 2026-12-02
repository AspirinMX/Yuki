package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/pkg/crypto"
)

// ResolvedLLMConfig describes the dynamically resolved upstream provider & model for one LLM call.
type ResolvedLLMConfig struct {
	BaseURL string
	APIKey  string
	Model   string
	Timeout time.Duration
}

// ResolvedEmbeddingConfig describes the dynamically resolved provider & model for Embeddings.
type ResolvedEmbeddingConfig struct {
	BaseURL    string
	APIKey     string
	Model      string
	Dimensions int
	Timeout    time.Duration
}

// LLMTargetResolver resolves live credentials and endpoint for the requested model name.
type LLMTargetResolver func(ctx context.Context, model string) (ResolvedLLMConfig, error)

// EmbeddingTargetResolver resolves live credentials, model, and dimensions for Embeddings.
type EmbeddingTargetResolver func(ctx context.Context) (ResolvedEmbeddingConfig, error)

// DynamicClient implements agent.LLMClient while dynamically routing every Responses API call
// to Admin-configured providers in PostgreSQL (caching underlying SDK clients by endpoint + key hash).
type DynamicClient struct {
	resolve   LLMTargetResolver
	auditHook LLMAuditHook

	mu      sync.RWMutex
	clients map[string]*Client
}

// NewDynamicClient constructs a dynamically-routed OpenAI Responses API adapter.
func NewDynamicClient(resolve LLMTargetResolver, auditHook LLMAuditHook) *DynamicClient {
	return &DynamicClient{
		resolve:   resolve,
		auditHook: auditHook,
		clients:   make(map[string]*Client),
	}
}

func (d *DynamicClient) getOrCreateClient(baseURL, apiKey string, timeout time.Duration) *Client {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	key := strings.TrimSpace(apiKey)
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	cacheKey := fmt.Sprintf("%s|%s|%d", base, crypto.SHA256Hex([]byte(key)), int(timeout.Seconds()))

	d.mu.RLock()
	if cl, ok := d.clients[cacheKey]; ok {
		d.mu.RUnlock()
		return cl
	}
	d.mu.RUnlock()

	cl := NewClient(Config{
		APIKey:    key,
		BaseURL:   base,
		Timeout:   timeout,
		AuditHook: d.auditHook,
	})

	d.mu.Lock()
	// Bound pool map size in case keys are rotated repeatedly over months of uptime.
	if len(d.clients) >= 32 {
		clear(d.clients)
	}
	d.clients[cacheKey] = cl
	d.mu.Unlock()
	return cl
}

// StreamResponse resolves the live provider for req.Model and streams POST /v1/responses.
func (d *DynamicClient) StreamResponse(
	ctx context.Context,
	req agent.LLMRequest,
	onItemDone func(item agent.LLMInputItem),
	onHeartbeat func(),
) (agent.LLMResponse, error) {
	if d == nil || d.resolve == nil {
		return agent.LLMResponse{}, fmt.Errorf("dynamic openai client resolver is not configured")
	}
	target, err := d.resolve(ctx, req.Model)
	if err != nil {
		return agent.LLMResponse{}, err
	}
	if strings.TrimSpace(req.Model) == "" && strings.TrimSpace(target.Model) != "" {
		req.Model = target.Model
	}
	cl := d.getOrCreateClient(target.BaseURL, target.APIKey, target.Timeout)
	return cl.StreamResponse(ctx, req, onItemDone, onHeartbeat)
}

// DynamicEmbeddingClient dynamically resolves embedding provider credentials, model, and dimensions
// from Admin-configured providers on each batch/query while sharing SDK clients & Redis vector cache.
type DynamicEmbeddingClient struct {
	resolve  EmbeddingTargetResolver
	cache    EmbedCache
	cacheTTL time.Duration

	mu        sync.RWMutex
	clients   map[string]*EmbeddingClient
	lastModel string
	lastDims  int
}

// NewDynamicEmbeddingClient creates a dynamically-routed OpenAI Embeddings adapter.
func NewDynamicEmbeddingClient(resolve EmbeddingTargetResolver, cache EmbedCache, cacheTTL time.Duration) *DynamicEmbeddingClient {
	if cacheTTL <= 0 {
		cacheTTL = defaultEmbedCacheTTL
	}
	return &DynamicEmbeddingClient{
		resolve:   resolve,
		cache:     cache,
		cacheTTL:  cacheTTL,
		clients:   make(map[string]*EmbeddingClient),
		lastModel: DefaultEmbeddingModel,
		lastDims:  DefaultEmbeddingDimensions,
	}
}

func (e *DynamicEmbeddingClient) Model() string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.lastModel != "" {
		return e.lastModel
	}
	return DefaultEmbeddingModel
}

func (e *DynamicEmbeddingClient) Dimensions() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	if e.lastDims > 0 {
		return e.lastDims
	}
	return DefaultEmbeddingDimensions
}

func (e *DynamicEmbeddingClient) resolveClient(ctx context.Context) (*EmbeddingClient, error) {
	if e == nil || e.resolve == nil {
		return nil, fmt.Errorf("dynamic embedding client resolver is not configured")
	}
	target, err := e.resolve(ctx)
	if err != nil {
		return nil, err
	}
	base := strings.TrimRight(strings.TrimSpace(target.BaseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	model := strings.TrimSpace(target.Model)
	if model == "" {
		model = DefaultEmbeddingModel
	}
	dims := target.Dimensions
	if dims <= 0 {
		dims = DefaultEmbeddingDimensions
	}
	key := strings.TrimSpace(target.APIKey)
	cacheKey := fmt.Sprintf("%s|%s|%s|%d", base, crypto.SHA256Hex([]byte(key)), model, dims)

	e.mu.RLock()
	if cl, ok := e.clients[cacheKey]; ok {
		e.mu.RUnlock()
		return cl, nil
	}
	e.mu.RUnlock()

	baseClient := NewClient(Config{
		APIKey:  key,
		BaseURL: base,
		Timeout: target.Timeout,
	})
	embClient := NewEmbeddingClient(baseClient, EmbeddingConfig{
		Model:      model,
		Dimensions: dims,
		CacheTTL:   e.cacheTTL,
	}, e.cache)

	e.mu.Lock()
	if len(e.clients) >= 32 {
		clear(e.clients)
	}
	e.clients[cacheKey] = embClient
	e.lastModel = model
	e.lastDims = dims
	e.mu.Unlock()
	return embClient, nil
}

func (e *DynamicEmbeddingClient) EmbedQuery(ctx context.Context, query string) ([]float32, error) {
	cl, err := e.resolveClient(ctx)
	if err != nil {
		return nil, err
	}
	return cl.EmbedQuery(ctx, query)
}

func (e *DynamicEmbeddingClient) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	cl, err := e.resolveClient(ctx)
	if err != nil {
		return nil, err
	}
	return cl.EmbedBatch(ctx, texts)
}

// ProbeOpenAICompatible performs a lightweight GET {baseURL}/models probe with the given API key
// to verify connectivity and credentials from the Admin Console.
func ProbeOpenAICompatible(ctx context.Context, baseURL, apiKey string, timeout time.Duration) (ok bool, latencyMS int64, modelsFound int, message string) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	hc := &http.Client{Timeout: timeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return false, 0, 0, fmt.Sprintf("invalid endpoint url: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(apiKey))
	req.Header.Set("Accept", "application/json")

	start := time.Now()
	resp, err := hc.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return false, latency, 0, fmt.Sprintf("request failed: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return false, latency, 0, fmt.Sprintf("authentication failed (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, latency, 0, fmt.Sprintf("upstream returned HTTP %d: %s", resp.StatusCode, trimMessage(string(body), 160))
	}

	var parsed struct {
		Data []any `json:"data"`
	}
	_ = json.Unmarshal(body, &parsed)
	return true, latency, len(parsed.Data), "connection verified"
}

func trimMessage(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
