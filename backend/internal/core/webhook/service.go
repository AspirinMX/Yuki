package webhook

import (
	"context"
	"encoding/base64"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
)

const inboundPathPrefix = "/api/v1/webhooks/in/"

// Repository defines PostgreSQL persistence for assistant inbound webhooks.
type Repository interface {
	ListByAssistant(ctx context.Context, userID, assistantID uuid.UUID) ([]Webhook, error)
	CountByAssistant(ctx context.Context, userID, assistantID uuid.UUID) (int, error)
	GetByID(ctx context.Context, userID, webhookID uuid.UUID) (Webhook, error)
	GetAdminByID(ctx context.Context, webhookID uuid.UUID) (AdminWebhook, error)
	GetActiveByTokenHash(ctx context.Context, tokenHash string) (Webhook, error)
	Create(ctx context.Context, wh Webhook) (Webhook, error)
	Update(ctx context.Context, wh Webhook) (Webhook, error)
	RotateToken(ctx context.Context, userID, webhookID uuid.UUID, tokenHash string, tokenCiphertext []byte, tokenPrefix string, now time.Time) (Webhook, error)
	SoftDelete(ctx context.Context, userID, webhookID uuid.UUID, now time.Time) error
	RecordDelivery(ctx context.Context, webhookID uuid.UUID, status, errMsg string, triggeredAt time.Time) error

	AdminList(ctx context.Context, filter AdminListFilter) ([]AdminWebhook, int, error)
	AdminSetDisabled(ctx context.Context, webhookID uuid.UUID, disabled bool, now time.Time) (AdminWebhook, error)
	AdminSoftDelete(ctx context.Context, webhookID uuid.UUID, now time.Time) error
}

// EventDispatcher delivers an inbound webhook event to the target assistant's durable Agent Loop.
type EventDispatcher interface {
	SignalScheduleDue(ctx context.Context, userID, assistantID uuid.UUID, evt agent.DueScheduleEvent) error
}

// Service manages assistant inbound webhooks and dispatches schema-less inbound events to agents.
type Service struct {
	repo          Repository
	dispatcher    EventDispatcher
	encryptionKey []byte
	nowFunc       func() time.Time
}

// NewService creates a webhook domain service.
func NewService(repo Repository, dispatcher EventDispatcher, encryptionKey string) *Service {
	return &Service{
		repo:          repo,
		dispatcher:    dispatcher,
		encryptionKey: crypto.DeriveKey32(encryptionKey),
		nowFunc:       func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) newToken() (plain, hash, prefix string, ciphertext []byte, err error) {
	raw, err := crypto.RandomToken(24)
	if err != nil {
		return "", "", "", nil, fmt.Errorf("generate webhook token: %w", err)
	}
	plain = "whk_" + raw
	hash = crypto.SHA256Hex([]byte(plain))
	prefix = plain
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	ciphertext, err = crypto.EncryptAESGCM(s.encryptionKey, []byte(plain))
	if err != nil {
		return "", "", "", nil, fmt.Errorf("encrypt webhook token: %w", err)
	}
	return plain, hash, prefix, ciphertext, nil
}

func (s *Service) hydrateOwnerToken(wh *Webhook) {
	if len(wh.TokenCiphertext) == 0 {
		return
	}
	plain, err := crypto.DecryptAESGCM(s.encryptionKey, wh.TokenCiphertext)
	if err != nil {
		return
	}
	wh.Token = string(plain)
	wh.Path = inboundPathPrefix + wh.Token
}

// ListByAssistant lists all active webhooks configured for one assistant, including owner URLs.
func (s *Service) ListByAssistant(ctx context.Context, userID, assistantID uuid.UUID) ([]Webhook, error) {
	items, err := s.repo.ListByAssistant(ctx, userID, assistantID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Webhook{}
	}
	for i := range items {
		s.hydrateOwnerToken(&items[i])
	}
	return items, nil
}

// Create provisions a new inbound webhook with a cryptographically random URL token.
func (s *Service) Create(ctx context.Context, userID, assistantID uuid.UUID, in CreateInput) (Webhook, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Webhook{}, domain.ValidationError("webhook name is required")
	}
	if utf8.RuneCountInString(name) > 80 {
		return Webhook{}, domain.ValidationError("webhook name must be at most 80 characters")
	}
	desc := strings.TrimSpace(in.Description)
	if utf8.RuneCountInString(desc) > 1000 {
		return Webhook{}, domain.ValidationError("webhook description must be at most 1000 characters")
	}

	count, err := s.repo.CountByAssistant(ctx, userID, assistantID)
	if err != nil {
		return Webhook{}, err
	}
	if count >= MaxWebhooksPerAssistant {
		return Webhook{}, domain.ValidationError("maximum %d webhooks per assistant reached", MaxWebhooksPerAssistant)
	}

	plain, hash, prefix, ct, err := s.newToken()
	if err != nil {
		return Webhook{}, err
	}

	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	now := s.nowFunc()
	wh := Webhook{
		ID:              id.New(),
		UserID:          userID,
		AssistantID:     assistantID,
		Name:            name,
		Description:     desc,
		TokenHash:       hash,
		TokenCiphertext: ct,
		TokenPrefix:     prefix,
		Enabled:         enabled,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	created, err := s.repo.Create(ctx, wh)
	if err != nil {
		return Webhook{}, err
	}
	created.Token = plain
	created.Path = inboundPathPrefix + plain
	return created, nil
}

// Update modifies an owned webhook's name, instruction hint, or enabled state.
func (s *Service) Update(ctx context.Context, userID, webhookID uuid.UUID, in UpdateInput) (Webhook, error) {
	wh, err := s.repo.GetByID(ctx, userID, webhookID)
	if err != nil {
		return Webhook{}, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return Webhook{}, domain.ValidationError("webhook name cannot be empty")
		}
		if utf8.RuneCountInString(name) > 80 {
			return Webhook{}, domain.ValidationError("webhook name must be at most 80 characters")
		}
		wh.Name = name
	}
	if in.Description != nil {
		desc := strings.TrimSpace(*in.Description)
		if utf8.RuneCountInString(desc) > 1000 {
			return Webhook{}, domain.ValidationError("webhook description must be at most 1000 characters")
		}
		wh.Description = desc
	}
	if in.Enabled != nil {
		wh.Enabled = *in.Enabled
	}
	wh.UpdatedAt = s.nowFunc()

	updated, err := s.repo.Update(ctx, wh)
	if err != nil {
		return Webhook{}, err
	}
	s.hydrateOwnerToken(&updated)
	return updated, nil
}

// RotateToken replaces the secret URL token immediately, invalidating the old URL.
func (s *Service) RotateToken(ctx context.Context, userID, webhookID uuid.UUID) (Webhook, error) {
	if _, err := s.repo.GetByID(ctx, userID, webhookID); err != nil {
		return Webhook{}, err
	}
	plain, hash, prefix, ct, err := s.newToken()
	if err != nil {
		return Webhook{}, err
	}
	updated, err := s.repo.RotateToken(ctx, userID, webhookID, hash, ct, prefix, s.nowFunc())
	if err != nil {
		return Webhook{}, err
	}
	updated.Token = plain
	updated.Path = inboundPathPrefix + plain
	return updated, nil
}

// Delete soft-deletes an owned webhook so future inbound calls immediately return 404.
func (s *Service) Delete(ctx context.Context, userID, webhookID uuid.UUID) error {
	return s.repo.SoftDelete(ctx, userID, webhookID, s.nowFunc())
}

// AdminList returns paginated webhooks across all users and assistants without exposing secret tokens.
func (s *Service) AdminList(ctx context.Context, filter AdminListFilter) ([]AdminWebhook, int, error) {
	if filter.Limit <= 0 || filter.Limit > 200 {
		filter.Limit = 50
	}
	if filter.Offset < 0 {
		filter.Offset = 0
	}
	items, total, err := s.repo.AdminList(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	if items == nil {
		items = []AdminWebhook{}
	}
	return items, total, nil
}

// AdminSetDisabled suspends or restores a webhook from the Admin Console.
func (s *Service) AdminSetDisabled(ctx context.Context, webhookID uuid.UUID, disabled bool) (AdminWebhook, error) {
	return s.repo.AdminSetDisabled(ctx, webhookID, disabled, s.nowFunc())
}

// AdminDelete soft-deletes any webhook from the Admin Console.
func (s *Service) AdminDelete(ctx context.Context, webhookID uuid.UUID) (AdminWebhook, error) {
	existing, err := s.repo.GetAdminByID(ctx, webhookID)
	if err != nil {
		return AdminWebhook{}, err
	}
	if err := s.repo.AdminSoftDelete(ctx, webhookID, s.nowFunc()); err != nil {
		return AdminWebhook{}, err
	}
	return existing, nil
}

// HandleInbound accepts ANY HTTP payload without schema validation and forwards it directly
// into the owning assistant's durable Agent Loop as an event trigger.
func (s *Service) HandleInbound(ctx context.Context, rawToken string, req InboundRequest) (InboundResult, error) {
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return InboundResult{}, domain.ErrNotFound
	}
	tokenHash := crypto.SHA256Hex([]byte(token))
	wh, err := s.repo.GetActiveByTokenHash(ctx, tokenHash)
	if err != nil {
		return InboundResult{}, err
	}

	now := s.nowFunc()
	if !wh.EffectiveEnabled() {
		reason := "webhook disabled"
		if wh.DisabledByAdmin {
			reason = "webhook suspended by administrator"
		}
		_ = s.repo.RecordDelivery(ctx, wh.ID, DeliveryStatusRejected, reason, now)
		return InboundResult{}, fmt.Errorf("%w: %s", domain.ErrForbidden, reason)
	}

	eventID := id.New()
	promptPayload := formatInboundEvent(wh, eventID, req)
	evt := agent.DueScheduleEvent{
		ScheduleID:    uuid.Nil,
		Name:          wh.Name,
		PromptPayload: promptPayload,
		TriggeredAt:   now,
		Kind:          agent.ScheduleKindWebhook,
	}

	if s.dispatcher != nil {
		if err := s.dispatcher.SignalScheduleDue(ctx, wh.UserID, wh.AssistantID, evt); err != nil {
			_ = s.repo.RecordDelivery(ctx, wh.ID, DeliveryStatusError, truncateRunes(err.Error(), 300), now)
			return InboundResult{}, fmt.Errorf("dispatch webhook event: %w", err)
		}
	}

	_ = s.repo.RecordDelivery(ctx, wh.ID, DeliveryStatusAccepted, "", now)
	return InboundResult{
		EventID:   eventID,
		WebhookID: wh.ID,
		Accepted:  true,
	}, nil
}

func formatInboundEvent(wh Webhook, eventID uuid.UUID, req InboundRequest) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "event_id: %s\n", eventID.String())
	fmt.Fprintf(&sb, "webhook_name: %s\n", wh.Name)
	if strings.TrimSpace(wh.Description) != "" {
		fmt.Fprintf(&sb, "handling_hint: %s\n", strings.TrimSpace(wh.Description))
	}
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = "POST"
	}
	fmt.Fprintf(&sb, "http_method: %s\n", method)
	if ct := strings.TrimSpace(req.ContentType); ct != "" {
		fmt.Fprintf(&sb, "content_type: %s\n", ct)
	}
	if q := strings.TrimSpace(req.Query); q != "" {
		fmt.Fprintf(&sb, "query: %s\n", truncateRunes(q, 1000))
	}
	if len(req.Headers) > 0 {
		keys := make([]string, 0, len(req.Headers))
		for k := range req.Headers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		sb.WriteString("headers:\n")
		for _, k := range keys {
			v := strings.TrimSpace(req.Headers[k])
			if v == "" {
				continue
			}
			fmt.Fprintf(&sb, "  %s: %s\n", k, truncateRunes(v, 300))
		}
	}
	sb.WriteString("raw_payload:\n")
	if len(req.Body) == 0 {
		sb.WriteString("(empty body)")
	} else if utf8.Valid(req.Body) {
		bodyText := string(req.Body)
		if utf8.RuneCountInString(bodyText) > MaxPayloadPromptRunes {
			bodyText = truncateRunes(bodyText, MaxPayloadPromptRunes) + "\n...(truncated)"
		} else if req.BodyTruncated {
			bodyText += "\n...(truncated at byte limit)"
		}
		sb.WriteString(bodyText)
	} else {
		sample := req.Body
		truncated := req.BodyTruncated
		if len(sample) > 4096 {
			sample = sample[:4096]
			truncated = true
		}
		fmt.Fprintf(&sb, "(non-UTF8 binary payload, %d bytes, base64): %s", len(req.Body), base64.StdEncoding.EncodeToString(sample))
		if truncated {
			sb.WriteString(" ...(truncated)")
		}
	}
	return strings.TrimSpace(sb.String())
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes])
}
