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
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/indexer"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/id"
)

func TestElasticsearchClientBulkRoutingAndHybridSearch(t *testing.T) {
	uid := id.New()
	aid := id.New()
	memID := id.New()

	var (
		bulkRaw    string
		searchReqs []map[string]any
		routings   []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.URL.Path == "/_bulk":
			b, _ := io.ReadAll(r.Body)
			bulkRaw = string(b)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"errors": false,
				"items": []map[string]any{
					{"update": map[string]any{"status": 200}},
					{"update": map[string]any{"status": 200}},
				},
			})

		case strings.HasSuffix(r.URL.Path, "/_search"):
			routings = append(routings, r.URL.Query().Get("routing"))
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			searchReqs = append(searchReqs, body)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"hits": map[string]any{
					"hits": []map[string]any{
						{"_id": memID.String(), "_score": 8.5},
					},
				},
			})

		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"acknowledged":true}`))
		}
	}))
	defer srv.Close()

	client, err := elasticsearch.NewClient(elasticsearch.Config{
		Addresses:     []string{srv.URL},
		EmbeddingDims: 4,
	})
	require.NoError(t, err)

	// 1. BulkApply writes NDJSON with mandatory routing=user_id.
	failed, err := client.BulkApply(context.Background(), []indexer.BulkOp{
		{
			Event: search.OutboxEvent{
				EventID:     id.New(),
				EventType:   search.EventEpisodicUpsert,
				ID:          memID,
				UserID:      uid,
				AssistantID: aid,
				Scope:       episodic.ScopeAssistant,
				Content:     "User prefers Gin framework",
				Tags:        []string{"golang"},
				IsActive:    true,
			},
			Embedding: []float32{0.1, 0.2, 0.3, 0.4},
		},
		{
			Event: search.OutboxEvent{
				EventID:     id.New(),
				EventType:   search.EventEpisodicPatchState,
				ID:          id.New(),
				UserID:      uid,
				AssistantID: aid,
				IsActive:    false,
			},
		},
	})
	require.NoError(t, err)
	require.Empty(t, failed)
	require.Contains(t, bulkRaw, `"routing":"`+uid.String()+`"`)
	require.Contains(t, bulkRaw, `"update"`)
	require.Contains(t, bulkRaw, `"doc_as_upsert":true`)

	// 2. SearchEpisodic executes BOTH BM25 and kNN requests routed by user_id.
	bm25, vec, err := client.SearchEpisodic(context.Background(), episodic.SearchQuery{
		UserID:      uid,
		AssistantID: aid,
		QueryText:   "Gin framework",
		QueryVector: []float32{0.1, 0.2, 0.3, 0.4},
	})
	require.NoError(t, err)
	require.Len(t, bm25, 1)
	require.Len(t, vec, 1)
	require.Equal(t, memID, bm25[0].ID)
	require.Equal(t, []string{uid.String(), uid.String()}, routings)
	require.Len(t, searchReqs, 2)
	_, hasQuery := searchReqs[0]["query"]
	_, hasKNN := searchReqs[1]["knn"]
	require.True(t, hasQuery)
	require.True(t, hasKNN)
}

func TestBulkReportsUnappliedMemoryStatePatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Elastic-Product", "Elasticsearch")
		_, _ = io.WriteString(w, `{"errors":true,"items":[{"update":{"status":404,"error":{"reason":"document missing"}}}]}`)
	}))
	defer server.Close()
	client, err := elasticsearch.NewClient(elasticsearch.Config{Addresses: []string{server.URL}})
	require.NoError(t, err)
	event := search.OutboxEvent{EventType: search.EventEpisodicPatchState, ID: id.New(), UserID: id.New()}
	failed, err := client.BulkApply(t.Context(), []indexer.BulkOp{{Event: event}})
	require.NoError(t, err)
	require.Len(t, failed, 1)
	require.Equal(t, event, failed[0].Event)
	require.Contains(t, failed[0].Error, "404")
}
