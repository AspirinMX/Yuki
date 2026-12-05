package openai_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/openai"
	"github.com/AspirinMX/yuki/internal/adapter/rustfs"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

type spyAuditRepo struct {
	mu     sync.Mutex
	outbox []string
}

func (r *spyAuditRepo) InsertControlPlaneWithOutbox(_ context.Context, ev audit.Event, _ string) (audit.Event, error) {
	return ev, nil
}
func (r *spyAuditRepo) InsertOutboxEvent(_ context.Context, _ uuid.UUID, topic, _, eventType string, _ []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.outbox = append(r.outbox, topic+":"+eventType)
	return nil
}
func (r *spyAuditRepo) ListControlPlane(_ context.Context, _ audit.ListFilter) ([]audit.Event, error) {
	return nil, nil
}

type spyObjectPutter struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func (p *spyObjectPutter) PutObject(_ context.Context, key, _ string, data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.objects == nil {
		p.objects = map[string][]byte{}
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	p.objects[key] = cp
	return nil
}

func TestStreamResponseSendsRealBase64UpstreamWhileAuditingBase64StrippedCopy(t *testing.T) {
	const realBase64 = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	var upstreamRawBody string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		upstreamRawBody = string(raw)

		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: response.created\ndata: {\"type\":\"response.created\",\"response\":{\"id\":\"resp_audit\"}}\n\n")
		fmt.Fprint(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_audit\",\"usage\":{\"input_tokens\":500,\"output_tokens\":20,\"input_tokens_details\":{\"cached_tokens\":300},\"output_tokens_details\":{\"reasoning_tokens\":5}}}}\n\n")
	}))
	defer srv.Close()

	repo := &spyAuditRepo{}
	putter := &spyObjectPutter{}
	archiveStore := rustfs.NewAuditArchiveSink(putter, "audit/archive")
	auditSvc := audit.NewService(repo, archiveStore, "yuki.audit.events.v1")

	client := openai.NewClient(openai.Config{
		APIKey:  "sk-test",
		BaseURL: srv.URL + "/v1",
		AuditHook: func(ctx context.Context, rec openai.LLMAuditRecord) {
			_, err := auditSvc.RecordLLMRawExchange(ctx, rec.Meta, rec.RawReqJSON, rec.RawRespJSON)
			require.NoError(t, err)
		},
	})

	_, err := client.StreamResponse(context.Background(), agent.LLMRequest{
		Model:            domain.DefaultModelName,
		ReasoningEffort:  domain.ReasoningMedium,
		PromptCacheKey:   "u:1:a:1:ep:1",
		AuditUserID:      "user-42",
		AuditAssistantID: "asst-7",
		AuditRunID:       "run-9",
		AuditStepNo:      2,
		Input: []agent.LLMInputItem{
			{
				Type: "message",
				Role: "user",
				Content: []agent.ContentPart{
					{Type: "input_text", Text: "analyze this screenshot"},
					{Type: "input_image", ImageURL: realBase64, Detail: "high"},
				},
			},
		},
	}, nil, nil)
	require.NoError(t, err)

	// 1. Platform Invariant #3: OpenAI upstream MUST receive the full Base64 Data URI intact!
	require.Contains(t, upstreamRawBody, realBase64)

	// 2. Audit Outbox MUST receive llm_raw_request event.
	require.Equal(t, []string{"yuki.audit.events.v1:llm_raw_request"}, repo.outbox)

	// 3. RustFS gzipped raw LLM archive MUST NOT contain the Base64 image bytes!
	require.Len(t, putter.objects, 1)
	for key, gzBytes := range putter.objects {
		require.True(t, strings.HasPrefix(key, "audit/llm-raw/"))
		gz, err := gzip.NewReader(bytes.NewReader(gzBytes))
		require.NoError(t, err)
		plain, err := io.ReadAll(gz)
		require.NoError(t, err)
		_ = gz.Close()

		text := string(plain)
		require.NotContains(t, text, "iVBORw0KGgo")
		require.Contains(t, text, "[base64_stripped mime=image/png sha256=")
		var bundle struct {
			Meta audit.LLMRawAuditMeta `json:"meta"`
		}
		require.NoError(t, json.Unmarshal(plain, &bundle))
		require.Equal(t, 1, bundle.Meta.RedactedBase64N)
		require.Equal(t, "user-42", bundle.Meta.UserID)
		require.Equal(t, 500, bundle.Meta.InputTokens)
		require.Equal(t, 300, bundle.Meta.CachedTokens)
	}
}
