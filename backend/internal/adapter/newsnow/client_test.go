package newsnow

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type memByteCache struct {
	data map[string][]byte
}

func (m *memByteCache) GetCachedBytes(_ context.Context, key string) ([]byte, bool, error) {
	b, ok := m.data[key]
	return b, ok, nil
}

func (m *memByteCache) SetCachedBytes(_ context.Context, key string, data []byte, _ time.Duration) error {
	if m.data == nil {
		m.data = make(map[string][]byte)
	}
	m.data[key] = append([]byte(nil), data...)
	return nil
}

func TestFetchSourceCachesAcrossUsersAndNormalizesItems(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		require.Equal(t, "/api/s", r.URL.Path)
		require.Equal(t, "hackernews", r.URL.Query().Get("id"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": "success",
			"id": "hackernews",
			"items": [
				{
					"id": 12345,
					"title": "Show HN: Yuki self-hosted agent",
					"url": "https://example.com/yuki",
					"mobileUrl": "https://m.example.com/yuki",
					"pubDate": 1764750000000
				},
				{
					"id": "empty-title",
					"title": "   ",
					"url": "https://example.com/skip"
				}
			]
		}`))
	}))
	defer srv.Close()

	cache := &memByteCache{}
	client := NewClient(Config{
		BaseURL:  srv.URL,
		CacheTTL: 15 * time.Minute,
	}, cache)

	items1, err := client.FetchSource(context.Background(), "hackernews")
	require.NoError(t, err)
	require.Len(t, items1, 1)
	require.Equal(t, "hackernews:12345", items1[0].ID)
	require.Equal(t, "Hacker News", items1[0].SourceName)
	require.Equal(t, "https://m.example.com/yuki", items1[0].EffectiveURL())
	require.False(t, items1[0].PublishedAt.IsZero())
	require.Equal(t, int32(1), hits.Load())

	// Second call must hit shared Redis cache instead of upstream NewsNow.
	items2, err := client.FetchSource(context.Background(), "hackernews")
	require.NoError(t, err)
	require.Equal(t, items1, items2)
	require.Equal(t, int32(1), hits.Load())
}
