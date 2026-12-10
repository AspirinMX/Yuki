package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/webhook"
)

type memWebhookRepo struct {
	items map[uuid.UUID]webhook.Webhook
}

func (r *memWebhookRepo) ListByAssistant(_ context.Context, userID, assistantID uuid.UUID) ([]webhook.Webhook, error) {
	var out []webhook.Webhook
	for _, wh := range r.items {
		if wh.UserID == userID && wh.AssistantID == assistantID {
			out = append(out, wh)
		}
	}
	return out, nil
}
func (r *memWebhookRepo) CountByAssistant(_ context.Context, userID, assistantID uuid.UUID) (int, error) {
	list, _ := r.ListByAssistant(context.Background(), userID, assistantID)
	return len(list), nil
}
func (r *memWebhookRepo) GetByID(_ context.Context, userID, webhookID uuid.UUID) (webhook.Webhook, error) {
	wh, ok := r.items[webhookID]
	if !ok || wh.UserID != userID {
		return webhook.Webhook{}, domain.ErrNotFound
	}
	return wh, nil
}
func (r *memWebhookRepo) GetAdminByID(_ context.Context, webhookID uuid.UUID) (webhook.AdminWebhook, error) {
	wh, ok := r.items[webhookID]
	if !ok {
		return webhook.AdminWebhook{}, domain.ErrNotFound
	}
	return webhook.AdminWebhook{ID: wh.ID, Name: wh.Name, Enabled: wh.Enabled, DisabledByAdmin: wh.DisabledByAdmin}, nil
}
func (r *memWebhookRepo) GetActiveByTokenHash(_ context.Context, tokenHash string) (webhook.Webhook, error) {
	for _, wh := range r.items {
		if wh.TokenHash == tokenHash {
			return wh, nil
		}
	}
	return webhook.Webhook{}, domain.ErrNotFound
}
func (r *memWebhookRepo) Create(_ context.Context, wh webhook.Webhook) (webhook.Webhook, error) {
	r.items[wh.ID] = wh
	return wh, nil
}
func (r *memWebhookRepo) Update(_ context.Context, wh webhook.Webhook) (webhook.Webhook, error) {
	r.items[wh.ID] = wh
	return wh, nil
}
func (r *memWebhookRepo) RotateToken(_ context.Context, userID, webhookID uuid.UUID, tokenHash string, tokenCiphertext []byte, tokenPrefix string, now time.Time) (webhook.Webhook, error) {
	wh := r.items[webhookID]
	wh.TokenHash = tokenHash
	wh.TokenCiphertext = tokenCiphertext
	wh.TokenPrefix = tokenPrefix
	wh.UpdatedAt = now
	r.items[webhookID] = wh
	return wh, nil
}
func (r *memWebhookRepo) SoftDelete(_ context.Context, _, webhookID uuid.UUID, _ time.Time) error {
	delete(r.items, webhookID)
	return nil
}
func (r *memWebhookRepo) RecordDelivery(_ context.Context, webhookID uuid.UUID, status, errMsg string, triggeredAt time.Time) error {
	wh := r.items[webhookID]
	wh.TriggerCount++
	wh.LastTriggeredAt = &triggeredAt
	wh.LastStatus = status
	wh.LastError = errMsg
	r.items[webhookID] = wh
	return nil
}
func (r *memWebhookRepo) AdminList(_ context.Context, _ webhook.AdminListFilter) ([]webhook.AdminWebhook, int, error) {
	return nil, 0, nil
}
func (r *memWebhookRepo) AdminSetDisabled(_ context.Context, webhookID uuid.UUID, disabled bool, now time.Time) (webhook.AdminWebhook, error) {
	wh := r.items[webhookID]
	wh.DisabledByAdmin = disabled
	wh.UpdatedAt = now
	r.items[webhookID] = wh
	return r.GetAdminByID(context.Background(), webhookID)
}
func (r *memWebhookRepo) AdminSoftDelete(_ context.Context, webhookID uuid.UUID, _ time.Time) error {
	delete(r.items, webhookID)
	return nil
}

type captureDispatcher struct {
	events []agent.DueScheduleEvent
}

func (c *captureDispatcher) SignalScheduleDue(_ context.Context, _, _ uuid.UUID, evt agent.DueScheduleEvent) error {
	c.events = append(c.events, evt)
	return nil
}

func TestInboundWebhookAcceptsArbitraryPayloadsAndStripsSecrets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &memWebhookRepo{items: make(map[uuid.UUID]webhook.Webhook)}
	disp := &captureDispatcher{}
	svc := webhook.NewService(repo, disp, "http-test-key-32-bytes")

	created, err := svc.Create(context.Background(), uuid.New(), uuid.New(), webhook.CreateInput{
		Name: "Monitoring Hook",
	})
	if err != nil {
		t.Fatalf("create webhook: %v", err)
	}

	r := gin.New()
	h := &webhookHandler{svc: svc, rl: NewRateLimiter(nil)}
	r.POST("/api/v1/webhooks/in/:token", h.inbound)
	r.GET("/api/v1/webhooks/in/:token", h.inbound)

	// 1. Plain non-JSON text with sensitive Authorization header that MUST be stripped.
	req := httptest.NewRequest(http.MethodPost, created.Path+"?source=uptime", bytes.NewBufferString("service=api status=DOWN"))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Authorization", "Bearer super-secret-value")
	req.Header.Set("X-Event-Type", "alert.fired")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["accepted"] != true {
		t.Fatalf("expected accepted=true, got %+v", resp)
	}
	if len(disp.events) != 1 {
		t.Fatalf("expected 1 dispatched event, got %d", len(disp.events))
	}
	payload := disp.events[0].PromptPayload
	if !strings.Contains(payload, "service=api status=DOWN") {
		t.Fatalf("expected raw body forwarded, got: %s", payload)
	}
	if !strings.Contains(payload, "X-Event-Type: alert.fired") {
		t.Fatalf("expected X-Event-Type forwarded, got: %s", payload)
	}
	if strings.Contains(payload, "super-secret-value") {
		t.Fatalf("sensitive Authorization header leaked into agent payload: %s", payload)
	}

	// 2. Empty-body GET ping also accepted.
	req2 := httptest.NewRequest(http.MethodGet, created.Path+"?ping=ok", nil)
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	if w2.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for GET webhook, got %d", w2.Code)
	}
}
