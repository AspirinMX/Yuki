package webhook

import (
	"time"

	"github.com/google/uuid"
)

const (
	// MaxWebhooksPerAssistant caps active inbound webhooks per assistant.
	MaxWebhooksPerAssistant = 20
	// MaxInboundBodyBytes limits raw inbound payload bytes forwarded to the agent.
	MaxInboundBodyBytes = 64 * 1024
	// MaxPayloadPromptRunes caps the formatted raw body length injected into <system-reminder>.
	MaxPayloadPromptRunes = 16000

	DeliveryStatusAccepted = "accepted"
	DeliveryStatusRejected = "rejected"
	DeliveryStatusError    = "error"
)

// Webhook represents a per-assistant inbound webhook configuration.
type Webhook struct {
	ID              uuid.UUID  `json:"id"`
	UserID          uuid.UUID  `json:"user_id"`
	AssistantID     uuid.UUID  `json:"assistant_id"`
	Name            string     `json:"name"`
	Description     string     `json:"description"`
	Token           string     `json:"token,omitempty"`
	TokenPrefix     string     `json:"token_prefix"`
	Path            string     `json:"path,omitempty"`
	Enabled         bool       `json:"enabled"`
	DisabledByAdmin bool       `json:"disabled_by_admin"`
	TriggerCount    int64      `json:"trigger_count"`
	LastTriggeredAt *time.Time `json:"last_triggered_at,omitempty"`
	LastStatus      string     `json:"last_status"`
	LastError       string     `json:"last_error,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`

	// Internal persistence fields (never serialized to JSON).
	TokenHash       string `json:"-"`
	TokenCiphertext []byte `json:"-"`
}

// EffectiveEnabled reports whether the webhook currently accepts inbound requests.
func (w Webhook) EffectiveEnabled() bool {
	return w.Enabled && !w.DisabledByAdmin
}

// AdminWebhook extends Webhook with owner and assistant display metadata for the Admin Console.
// Secret Token and Path are intentionally omitted from admin views.
type AdminWebhook struct {
	ID              uuid.UUID  `json:"id"`
	UserID          uuid.UUID  `json:"user_id"`
	UserEmail       string     `json:"user_email"`
	Username        string     `json:"username"`
	UserDisplayName string     `json:"user_display_name"`
	AssistantID     uuid.UUID  `json:"assistant_id"`
	AssistantName   string     `json:"assistant_name"`
	Name            string     `json:"name"`
	Description     string     `json:"description"`
	TokenPrefix     string     `json:"token_prefix"`
	Enabled         bool       `json:"enabled"`
	DisabledByAdmin bool       `json:"disabled_by_admin"`
	TriggerCount    int64      `json:"trigger_count"`
	LastTriggeredAt *time.Time `json:"last_triggered_at,omitempty"`
	LastStatus      string     `json:"last_status"`
	LastError       string     `json:"last_error,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// CreateInput creates a new inbound webhook bound to a specific assistant.
type CreateInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     *bool  `json:"enabled,omitempty"`
}

// UpdateInput modifies user-editable fields on an existing inbound webhook.
type UpdateInput struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Enabled     *bool   `json:"enabled,omitempty"`
}

// AdminListFilter filters webhooks in the Admin Console.
type AdminListFilter struct {
	Query  string
	Status string // "" | "active" | "disabled" | "admin_disabled"
	Limit  int
	Offset int
}

// InboundRequest captures an arbitrary unvalidated HTTP webhook delivery.
type InboundRequest struct {
	Method        string
	ContentType   string
	Query         string
	Headers       map[string]string
	Body          []byte
	BodyTruncated bool
	RemoteIP      string
}

// InboundResult is returned synchronously to the webhook caller once the event is accepted.
type InboundResult struct {
	EventID   uuid.UUID `json:"event_id"`
	WebhookID uuid.UUID `json:"webhook_id"`
	Accepted  bool      `json:"accepted"`
}
