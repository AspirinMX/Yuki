package openai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/openai"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

func TestStreamResponseEnforcesInvariantsAndStreamsToolItems(t *testing.T) {
	var receivedBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/responses", r.URL.Path)
		require.Equal(t, http.MethodPost, r.Method)
		require.NoError(t, json.NewDecoder(r.Body).Decode(&receivedBody))

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		events := []struct {
			name string
			data string
		}{
			{"response.created", `{"type":"response.created","response":{"id":"resp_123"}}`},
			{"response.output_item.done", `{"type":"response.output_item.done","item":{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"thinking"}],"encrypted_content":"ENC_BLOB_ABC"}}`},
			{"response.output_item.done", `{"type":"response.output_item.done","item":{"type":"function_call","id":"fc_1","call_id":"call_1","name":"send_message","arguments":"{\"content\":\"hi\"}"}}`},
			{"response.completed", `{"type":"response.completed","response":{"id":"resp_123","usage":{"input_tokens":1000,"output_tokens":50,"input_tokens_details":{"cached_tokens":800},"output_tokens_details":{"reasoning_tokens":20}}}}`},
		}
		for _, e := range events {
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.name, e.data)
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer srv.Close()

	client := openai.NewClient(openai.Config{
		APIKey:  "sk-test",
		BaseURL: srv.URL + "/v1",
	})

	var streamedTools atomic.Int32
	resp, err := client.StreamResponse(context.Background(), agent.LLMRequest{
		Model:           domain.DefaultModelName,
		Instructions:    "test",
		MaxOutputTokens: domain.AstraMaxOutputTokens,
		ReasoningEffort: domain.ReasoningXHigh,
		PromptCacheKey:  "u:1:a:1:ep:1",
		Input: []agent.LLMInputItem{
			{
				Type:             "reasoning",
				ID:               "rs_prev",
				EncryptedContent: "PREV_ENC_CHAIN",
			},
			{
				Type: "message",
				Role: "user",
				Content: []agent.ContentPart{
					{Type: "input_text", Text: "check this image"},
					{Type: "input_image", ImageURL: "data:image/png;base64,iVBORw0KGgo=", Detail: "auto"},
				},
			},
		},
	}, func(item agent.LLMInputItem) {
		if item.Type == "function_call" {
			streamedTools.Add(1)
		}
	}, nil)

	require.NoError(t, err)
	require.Equal(t, int32(1), streamedTools.Load())
	require.Equal(t, "resp_123", resp.ID)
	require.Equal(t, 1000, resp.Usage.InputTokens)
	require.Equal(t, 800, resp.Usage.CachedTokens)
	require.Len(t, resp.OutputItems, 2)
	require.Equal(t, "ENC_BLOB_ABC", resp.OutputItems[0].EncryptedContent)

	// Verify outbound request strictly respects all platform invariants:
	require.Equal(t, false, receivedBody["store"])
	require.Equal(t, true, receivedBody["stream"])
	require.Nil(t, receivedBody["previous_response_id"])
	require.Equal(t, []any{"reasoning.encrypted_content"}, receivedBody["include"])
	require.Equal(t, "u:1:a:1:ep:1", receivedBody["prompt_cache_key"])
	// Verify encrypted_content from prior turn was replayed verbatim.
	inputArr := receivedBody["input"].([]any)
	firstItem := inputArr[0].(map[string]any)
	require.Equal(t, "PREV_ENC_CHAIN", firstItem["encrypted_content"])
}

func TestStreamResponseRejectsRawURLMultimodalInput(t *testing.T) {
	client := openai.NewClient(openai.Config{APIKey: "sk-test", BaseURL: "http://127.0.0.1:1"})
	_, err := client.StreamResponse(context.Background(), agent.LLMRequest{
		Model:           domain.DefaultModelName,
		ReasoningEffort: domain.ReasoningHigh,
		Input: []agent.LLMInputItem{
			{
				Type: "message",
				Role: "user",
				Content: []agent.ContentPart{
					{Type: "input_image", ImageURL: "https://example.com/pic.png"},
				},
			},
		},
	}, nil, nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "Base64")
}

func TestStreamResponseAlwaysSendsCompliantPromptCacheKey(t *testing.T) {
	var receivedKeys []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		key, _ := body["prompt_cache_key"].(string)
		receivedKeys = append(receivedKeys, key)

		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_ck\",\"usage\":{\"input_tokens\":10,\"output_tokens\":2}}}\n\n")
	}))
	defer srv.Close()

	client := openai.NewClient(openai.Config{APIKey: "sk-test", BaseURL: srv.URL + "/v1"})
	baseInput := []agent.LLMInputItem{{
		Type:    "message",
		Role:    "user",
		Content: []agent.ContentPart{{Type: "input_text", Text: "hello"}},
	}}

	// 1. Omitted PromptCacheKey -> deterministic auto key <= 64 chars.
	_, err := client.StreamResponse(context.Background(), agent.LLMRequest{
		Model:        domain.DefaultModelName,
		Instructions: "stable instructions",
		Input:        baseInput,
	}, nil, nil)
	require.NoError(t, err)

	_, err = client.StreamResponse(context.Background(), agent.LLMRequest{
		Model:        domain.DefaultModelName,
		Instructions: "stable instructions",
		Input:        baseInput,
	}, nil, nil)
	require.NoError(t, err)

	// 2. Oversized (> 64 chars) PromptCacheKey -> deterministically hashed <= 64 chars.
	oversized := "u:01a23469-9ffc-78a4-bb6c-79a875053d3c:a:01a23765-8186-7026-bbbb-fc5fedb7cebb:curator"
	require.Greater(t, len(oversized), 64)
	_, err = client.StreamResponse(context.Background(), agent.LLMRequest{
		Model:          domain.DefaultModelName,
		PromptCacheKey: oversized,
		Input:          baseInput,
	}, nil, nil)
	require.NoError(t, err)

	_, err = client.StreamResponse(context.Background(), agent.LLMRequest{
		Model:          domain.DefaultModelName,
		PromptCacheKey: oversized,
		Input:          baseInput,
	}, nil, nil)
	require.NoError(t, err)

	require.Len(t, receivedKeys, 4)
	require.NotEmpty(t, receivedKeys[0])
	require.LessOrEqual(t, len(receivedKeys[0]), 64)
	require.Equal(t, receivedKeys[0], receivedKeys[1], "auto-derived prompt_cache_key must be deterministic")

	require.NotEmpty(t, receivedKeys[2])
	require.LessOrEqual(t, len(receivedKeys[2]), 64)
	require.Equal(t, receivedKeys[2], receivedKeys[3], "hashed oversized prompt_cache_key must be deterministic")
}

type memEmbedCache struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (m *memEmbedCache) GetCachedBytes(_ context.Context, key string) ([]byte, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.data[key]
	return b, ok, nil
}

func (m *memEmbedCache) SetCachedBytes(_ context.Context, key string, data []byte, _ time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = make(map[string][]byte)
	}
	m.data[key] = append([]byte(nil), data...)
	return nil
}

func TestEmbeddingClientBatchesAndCachesQueries(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/embeddings", r.URL.Path)
		hits.Add(1)

		var req struct {
			Model      string   `json:"model"`
			Dimensions int      `json:"dimensions"`
			Input      []string `json:"input"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		require.Equal(t, "text-embedding-3-small", req.Model)
		require.Equal(t, 4, req.Dimensions)

		data := make([]map[string]any, 0, len(req.Input))
		for i := range req.Input {
			data = append(data, map[string]any{
				"object":    "embedding",
				"index":     i,
				"embedding": []float64{float64(i) + 0.1, 0.2, 0.3, 0.4},
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"model":  req.Model,
			"data":   data,
		})
	}))
	defer srv.Close()

	base := openai.NewClient(openai.Config{APIKey: "sk-test", BaseURL: srv.URL + "/v1"})
	cache := &memEmbedCache{}
	ec := openai.NewEmbeddingClient(base, openai.EmbeddingConfig{
		Model:      "text-embedding-3-small",
		Dimensions: 4,
	}, cache)

	// First EmbedQuery hits upstream; second hits cache.
	v1, err := ec.EmbedQuery(context.Background(), "golang gin preferences")
	require.NoError(t, err)
	require.Len(t, v1, 4)
	require.Equal(t, int32(1), hits.Load())

	v2, err := ec.EmbedQuery(context.Background(), "golang gin preferences")
	require.NoError(t, err)
	require.Equal(t, v1, v2)
	require.Equal(t, int32(1), hits.Load(), "second identical query must hit cache")

	// Batch larger than 64 splits into 2 upstream calls cleanly.
	inputs := make([]string, 70)
	for i := range inputs {
		inputs[i] = fmt.Sprintf("chunk %d", i)
	}
	vecs, err := ec.EmbedBatch(context.Background(), inputs)
	require.NoError(t, err)
	require.Len(t, vecs, 70)
	require.Equal(t, int32(3), hits.Load(), "70 texts should split into 64 + 6 batches")
}
