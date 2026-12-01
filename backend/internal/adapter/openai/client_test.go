package openai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/dot/internal/adapter/openai"
	"github.com/AspirinMX/dot/internal/core/agent"
	"github.com/AspirinMX/dot/internal/core/domain"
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
