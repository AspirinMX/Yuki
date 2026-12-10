package webhook

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

type fakeRepo struct {
	items map[uuid.UUID]Webhook
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{items: make(map[uuid.UUID]Webhook)}
}

func (r *fakeRepo) ListByAssistant(_ context.Context, userID, assistantID uuid.UUID) ([]Webhook, error) {
	var out []Webhook
	for _, wh := range r.items {
		if wh.UserID == userID && wh.AssistantID == assistantID {
			out = append(out, wh)
		}
	}
	return out, nil
}

func (r *fakeRepo) CountByAssistant(_ context.Context, userID, assistantID uuid.UUID) (int, error) {
	n := 0
	for _, wh := range r.items {
		if wh.UserID == userID && wh.AssistantID == assistantID {
			n++
		}
	}
	return n, nil
}

func (r *fakeRepo) GetByID(_ context.Context, userID, webhookID uuid.UUID) (Webhook, error) {
	wh, ok := r.items[webhookID]
	if !ok || wh.UserID != userID {
		return Webhook{}, domain.ErrNotFound
	}
	return wh, nil
}

func (r *fakeRepo) GetAdminByID(_ context.Context, webhookID uuid.UUID) (AdminWebhook, error) {
	wh, ok := r.items[webhookID]
	if !ok {
		return AdminWebhook{}, domain.ErrNotFound
	}
	return AdminWebhook{
		ID:              wh.ID,
		UserID:          wh.UserID,
		AssistantID:     wh.AssistantID,
		Name:            wh.Name,
		Description:     wh.Description,
		TokenPrefix:     wh.TokenPrefix,
		Enabled:         wh.Enabled,
		DisabledByAdmin: wh.DisabledByAdmin,
		TriggerCount:    wh.TriggerCount,
		LastTriggeredAt: wh.LastTriggeredAt,
		LastStatus:      wh.LastStatus,
		LastError:       wh.LastError,
		CreatedAt:       wh.CreatedAt,
		UpdatedAt:       wh.UpdatedAt,
	}, nil
}

func (r *fakeRepo) GetActiveByTokenHash(_ context.Context, tokenHash string) (Webhook, error) {
	for _, wh := range r.items {
		if wh.TokenHash == tokenHash {
			return wh, nil
		}
	}
	return Webhook{}, domain.ErrNotFound
}

func (r *fakeRepo) Create(_ context.Context, wh Webhook) (Webhook, error) {
	r.items[wh.ID] = wh
	return wh, nil
}

func (r *fakeRepo) Update(_ context.Context, wh Webhook) (Webhook, error) {
	if _, ok := r.items[wh.ID]; !ok {
		return Webhook{}, domain.ErrNotFound
	}
	r.items[wh.ID] = wh
	return wh, nil
}

func (r *fakeRepo) RotateToken(_ context.Context, userID, webhookID uuid.UUID, tokenHash string, tokenCiphertext []byte, tokenPrefix string, now time.Time) (Webhook, error) {
	wh, ok := r.items[webhookID]
	if !ok || wh.UserID != userID {
		return Webhook{}, domain.ErrNotFound
	}
	wh.TokenHash = tokenHash
	wh.TokenCiphertext = tokenCiphertext
	wh.TokenPrefix = tokenPrefix
	wh.UpdatedAt = now
	r.items[webhookID] = wh
	return wh, nil
}

func (r *fakeRepo) SoftDelete(_ context.Context, userID, webhookID uuid.UUID, _ time.Time) error {
	wh, ok := r.items[webhookID]
	if !ok || wh.UserID != userID {
		return domain.ErrNotFound
	}
	delete(r.items, webhookID)
	return nil
}

func (r *fakeRepo) RecordDelivery(_ context.Context, webhookID uuid.UUID, status, errMsg string, triggeredAt time.Time) error {
	wh, ok := r.items[webhookID]
	if !ok {
		return domain.ErrNotFound
	}
	wh.TriggerCount++
	wh.LastTriggeredAt = &triggeredAt
	wh.LastStatus = status
	wh.LastError = errMsg
	r.items[webhookID] = wh
	return nil
}

func (r *fakeRepo) AdminList(_ context.Context, _ AdminListFilter) ([]AdminWebhook, int, error) {
	var out []AdminWebhook
	for id := range r.items {
		item, _ := r.GetAdminByID(context.Background(), id)
		out = append(out, item)
	}
	return out, len(out), nil
}

func (r *fakeRepo) AdminSetDisabled(_ context.Context, webhookID uuid.UUID, disabled bool, now time.Time) (AdminWebhook, error) {
	wh, ok := r.items[webhookID]
	if !ok {
		return AdminWebhook{}, domain.ErrNotFound
	}
	wh.DisabledByAdmin = disabled
	wh.UpdatedAt = now
	r.items[webhookID] = wh
	return r.GetAdminByID(context.Background(), webhookID)
}

func (r *fakeRepo) AdminSoftDelete(_ context.Context, webhookID uuid.UUID, _ time.Time) error {
	if _, ok := r.items[webhookID]; !ok {
		return domain.ErrNotFound
	}
	delete(r.items, webhookID)
	return nil
}

type fakeDispatcher struct {
	events []agent.DueScheduleEvent
}

func (d *fakeDispatcher) SignalScheduleDue(_ context.Context, _, _ uuid.UUID, evt agent.DueScheduleEvent) error {
	d.events = append(d.events, evt)
	return nil
}

func TestWebhookLifecycleAndSchemaLessInbound(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	disp := &fakeDispatcher{}
	svc := NewService(repo, disp, "test-webhook-encryption-key-32-bytes")

	uid := uuid.New()
	aid := uuid.New()

	// Create multiple webhooks for the same assistant.
	w1, err := svc.Create(ctx, uid, aid, CreateInput{
		Name:        "GitHub Push",
		Description: "Summarize commits and alert me on main branch pushes",
	})
	if err != nil {
		t.Fatalf("create w1: %v", err)
	}
	if !strings.HasPrefix(w1.Token, "whk_") {
		t.Fatalf("expected whk_ token prefix, got %q", w1.Token)
	}
	if w1.Path != "/api/v1/webhooks/in/"+w1.Token {
		t.Fatalf("unexpected path: %q", w1.Path)
	}

	w2, err := svc.Create(ctx, uid, aid, CreateInput{
		Name: "Server Alerts",
	})
	if err != nil {
		t.Fatalf("create w2: %v", err)
	}

	list, err := svc.ListByAssistant(ctx, uid, aid)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 webhooks, got %d", len(list))
	}

	// Deliver arbitrary NON-JSON plain text payload (must NOT fail schema validation).
	res, err := svc.HandleInbound(ctx, w1.Token, InboundRequest{
		Method:      "POST",
		ContentType: "text/plain",
		Query:       "env=prod",
		Headers:     map[string]string{"X-GitHub-Event": "push"},
		Body:        []byte("ALERT: CPU 98% on node-03 (not json at all!)"),
	})
	if err != nil {
		t.Fatalf("inbound plain text: %v", err)
	}
	if !res.Accepted || res.WebhookID != w1.ID {
		t.Fatalf("unexpected inbound result: %+v", res)
	}
	if len(disp.events) != 1 {
		t.Fatalf("expected 1 dispatched event, got %d", len(disp.events))
	}
	evt := disp.events[0]
	if evt.Kind != agent.ScheduleKindWebhook {
		t.Fatalf("expected webhook kind, got %q", evt.Kind)
	}
	if evt.ScheduleID != uuid.Nil {
		t.Fatalf("expected nil schedule id, got %s", evt.ScheduleID)
	}
	if !strings.Contains(evt.PromptPayload, "ALERT: CPU 98% on node-03") {
		t.Fatalf("expected raw body in payload, got: %s", evt.PromptPayload)
	}
	if !strings.Contains(evt.PromptPayload, "X-GitHub-Event: push") {
		t.Fatalf("expected safe header in payload, got: %s", evt.PromptPayload)
	}

	// Admin suspend blocks delivery even while user enabled=true.
	if _, err := svc.AdminSetDisabled(ctx, w1.ID, true); err != nil {
		t.Fatalf("admin suspend: %v", err)
	}
	_, err = svc.HandleInbound(ctx, w1.Token, InboundRequest{Body: []byte(`{"ok":true}`)})
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden when suspended by admin, got %v", err)
	}

	// Rotate invalidates old token and activates new token.
	oldToken := w2.Token
	rotated, err := svc.RotateToken(ctx, uid, w2.ID)
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if rotated.Token == oldToken {
		t.Fatalf("expected rotated token to differ from old token")
	}
	if _, err := svc.HandleInbound(ctx, oldToken, InboundRequest{}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected old token to return ErrNotFound, got %v", err)
	}
	if _, err := svc.HandleInbound(ctx, rotated.Token, InboundRequest{Method: "GET", Query: "ping=1"}); err != nil {
		t.Fatalf("expected rotated token to succeed, got %v", err)
	}
}
