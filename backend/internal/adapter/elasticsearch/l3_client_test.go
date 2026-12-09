package elasticsearch_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/elasticsearch"
	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/internal/core/memory/summary"
	"github.com/AspirinMX/yuki/pkg/id"
)

func TestBulkApplyAndSearchContextChunks(t *testing.T) {
	uid, aid := id.New(), id.New()
	var bulkRaw string
	var searchRaw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/_bulk":
			b, _ := io.ReadAll(r.Body)
			bulkRaw = string(b)
			_ = json.NewEncoder(w).Encode(map[string]any{"errors": false, "items": []map[string]any{
				{"update": map[string]any{"status": 200}},
				{"update": map[string]any{"status": 200}},
			}})
		case strings.HasSuffix(r.URL.Path, "/_search"):
			b, _ := io.ReadAll(r.Body)
			searchRaw = string(b)
			_ = json.NewEncoder(w).Encode(map[string]any{"hits": map[string]any{"hits": []map[string]any{
				{"_id": "7:0", "_score": 3.2},
			}}})
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"acknowledged":true}`))
		}
	}))
	defer srv.Close()
	client, err := elasticsearch.NewClient(elasticsearch.Config{Addresses: []string{srv.URL}, EmbeddingDims: 2})
	require.NoError(t, err)
	summaryID := id.New()
	failed, err := client.BulkApply(context.Background(), []indexer.BulkOp{
		{Event: search.OutboxEvent{EventID: id.New(), EventType: search.EventSummaryChunkUpsert, ID: id.New(), UserID: uid, AssistantID: aid, SummaryID: &summaryID, Epoch: 1, Content: "log", IsActive: true}, Embedding: []float32{0.1, 0.2}},
		{Event: search.OutboxEvent{EventID: id.New(), EventType: search.EventContextChunkUpsert, ID: id.New(), UserID: uid, AssistantID: aid, ItemID: 7, ItemType: "user_message", Epoch: 1, Content: "hello", IsActive: true}},
	})
	require.NoError(t, err)
	require.Empty(t, failed)
	require.Contains(t, bulkRaw, "yuki_summary_chunks_v1")
	require.Contains(t, bulkRaw, "yuki_context_items_v1")
	require.Contains(t, bulkRaw, "7:0")
	require.Contains(t, bulkRaw, `"routing":"`+uid.String()+`"`)

	hits, err := client.SearchContextItems(context.Background(), summary.DetailSearchQuery{UserID: uid, AssistantID: aid, Epoch: 1, QueryText: "hello"})
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, int64(7), hits[0].ItemID)
	require.Contains(t, searchRaw, "function_score")
	require.Contains(t, searchRaw, `"epoch":1`)
}
