package tavily_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/tavily"
)

type memCache struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (m *memCache) GetCachedBytes(ctx context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[key]
	return v, ok, nil
}

func (m *memCache) SetCachedBytes(ctx context.Context, key string, data []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = make(map[string][]byte)
	}
	m.data[key] = data
	return nil
}

func TestTavilySearchAndExtractWithCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/search":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"query": "golang 1.27",
				"results": []map[string]any{
					{"title": "Go 1.27 Release", "url": "https://go.dev/doc/go1.27", "content": "New features", "score": 0.99},
				},
			})
		case "/extract":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"url": "https://go.dev/doc/go1.27", "raw_content": "Full article text"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := tavily.NewClient(tavily.Config{
		APIKey:  "tvly-test",
		BaseURL: srv.URL,
	}, &memCache{})

	res1, err := client.Search(context.Background(), tavily.SearchRequest{Query: "golang 1.27"})
	require.NoError(t, err)
	require.False(t, res1.Cached)
	require.Len(t, res1.Results, 1)
	require.Equal(t, int32(1), hits.Load())

	// Identical query hits cache without hitting upstream Tavily API again.
	res2, err := client.Search(context.Background(), tavily.SearchRequest{Query: "golang 1.27"})
	require.NoError(t, err)
	require.True(t, res2.Cached)
	require.Equal(t, int32(1), hits.Load())

	ext, err := client.Extract(context.Background(), tavily.ExtractRequest{URLs: []string{"https://go.dev/doc/go1.27"}})
	require.NoError(t, err)
	require.Len(t, ext.Results, 1)
	require.Equal(t, "Full article text", ext.Results[0].RawContent)
	require.Equal(t, int32(2), hits.Load())
}

func TestTavilyMCPSearchExtractAndProbe(t *testing.T) {
	var (
		mu       sync.Mutex
		seenAuth string
		hits     atomic.Int32
	)

	mcpServer := mcpsdk.NewServer(&mcpsdk.Implementation{
		Name:    "tavily-mcp-test",
		Version: "1.0.0",
	}, nil)

	mcpServer.AddTool(&mcpsdk.Tool{
		Name:        "tavily_search",
		Description: "Search the web",
		InputSchema: map[string]any{"type": "object"},
	}, func(_ context.Context, req *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		hits.Add(1)
		mu.Lock()
		auth := seenAuth
		mu.Unlock()
		if auth != "Bearer tvly-secret" {
			return &mcpsdk.CallToolResult{
				IsError: true,
				Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: "Unauthorized: invalid API key"}},
			}, nil
		}
		payload, _ := json.Marshal(map[string]any{
			"query": "mcp test",
			"results": []map[string]any{
				{"title": "Tavily MCP", "url": "https://docs.tavily.com/mcp", "content": "MCP works", "score": 0.98},
			},
		})
		return &mcpsdk.CallToolResult{
			Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: string(payload)}},
		}, nil
	})

	mcpServer.AddTool(&mcpsdk.Tool{
		Name:        "tavily_extract",
		Description: "Extract web pages",
		InputSchema: map[string]any{"type": "object"},
	}, func(_ context.Context, _ *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		hits.Add(1)
		payload, _ := json.Marshal(map[string]any{
			"results": []map[string]any{
				{"url": "https://docs.tavily.com/mcp", "raw_content": "Extracted MCP doc"},
			},
		})
		return &mcpsdk.CallToolResult{
			Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: string(payload)}},
		}, nil
	})

	handler := mcpsdk.NewStreamableHTTPHandler(func(_ *http.Request) *mcpsdk.Server {
		return mcpServer
	}, &mcpsdk.StreamableHTTPOptions{Stateless: true})

	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenAuth = r.Header.Get("Authorization")
		mu.Unlock()
		handler.ServeHTTP(w, r)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	mcpURL := srv.URL + "/mcp"

	// Valid key probe succeeds with MCP message.
	ok, _, msg := tavily.ProbeTavily(context.Background(), mcpURL, "tvly-secret", 5*time.Second)
	require.True(t, ok, msg)
	require.Contains(t, msg, "MCP")

	// Invalid key probe surfaces MCP error cleanly.
	okBad, _, msgBad := tavily.ProbeTavily(context.Background(), mcpURL, "tvly-wrong", 5*time.Second)
	require.False(t, okBad)
	require.Contains(t, msgBad, "Unauthorized")

	// Search + Redis cache hit + Extract over Streamable HTTP MCP.
	hitsBefore := hits.Load()
	client := tavily.NewClient(tavily.Config{
		APIKey:  "tvly-secret",
		BaseURL: mcpURL,
	}, &memCache{})

	res1, err := client.Search(context.Background(), tavily.SearchRequest{Query: "mcp test"})
	require.NoError(t, err)
	require.False(t, res1.Cached)
	require.Len(t, res1.Results, 1)
	require.Equal(t, "Tavily MCP", res1.Results[0].Title)
	require.Equal(t, hitsBefore+1, hits.Load())

	res2, err := client.Search(context.Background(), tavily.SearchRequest{Query: "mcp test"})
	require.NoError(t, err)
	require.True(t, res2.Cached)
	require.Equal(t, hitsBefore+1, hits.Load())

	ext, err := client.Extract(context.Background(), tavily.ExtractRequest{URLs: []string{"https://docs.tavily.com/mcp"}})
	require.NoError(t, err)
	require.Len(t, ext.Results, 1)
	require.Equal(t, "Extracted MCP doc", ext.Results[0].RawContent)
	require.Equal(t, hitsBefore+2, hits.Load())
}
