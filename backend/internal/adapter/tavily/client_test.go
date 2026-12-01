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

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/dot/internal/adapter/tavily"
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
