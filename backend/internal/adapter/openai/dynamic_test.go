package openai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestProbeOpenAICompatible(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-good-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"id": "gpt-6.2-astra"}, {"id": "text-embedding-3-small"}},
		})
	}))
	defer srv.Close()

	ok, _, count, _ := ProbeOpenAICompatible(context.Background(), srv.URL+"/v1", "sk-good-key", 5*time.Second)
	require.True(t, ok)
	require.Equal(t, 2, count)

	okBad, _, _, msg := ProbeOpenAICompatible(context.Background(), srv.URL+"/v1", "sk-wrong", 5*time.Second)
	require.False(t, okBad)
	require.Contains(t, msg, "401")
}

func TestDynamicEmbeddingClientRoutesLiveTargets(t *testing.T) {
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data": []map[string]any{
				{"object": "embedding", "index": 0, "embedding": []float64{0.1, 0.2, 0.3}},
			},
		})
	}))
	defer srv.Close()

	currentKey := "sk-key-v1"
	dyn := NewDynamicEmbeddingClient(func(_ context.Context) (ResolvedEmbeddingConfig, error) {
		return ResolvedEmbeddingConfig{
			BaseURL:    srv.URL + "/v1",
			APIKey:     currentKey,
			Model:      "text-embedding-3-small",
			Dimensions: 3,
		}, nil
	}, nil, 0)

	vec, err := dyn.EmbedQuery(context.Background(), "hello world")
	require.NoError(t, err)
	require.Len(t, vec, 3)
	require.Equal(t, "Bearer sk-key-v1", seenAuth)
	require.Equal(t, 3, dyn.Dimensions())

	// Rotate API key dynamically and ensure next call picks it up immediately.
	currentKey = "sk-key-v2"
	_, err = dyn.EmbedQuery(context.Background(), "hello world 2")
	require.NoError(t, err)
	require.Equal(t, "Bearer sk-key-v2", seenAuth)
}
