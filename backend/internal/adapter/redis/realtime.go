package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

func userEventChannel(userID uuid.UUID) string {
	return "ws:user:" + userID.String() + ":events"
}

func wsTicketKey(ticket string) string {
	return "ws:session-ticket:" + ticket
}

func assistantStatusKey(assistantID uuid.UUID) string {
	return "assistant:" + assistantID.String() + ":status"
}

// SaveWSTicket persists a short-lived one-time WebSocket handshake ticket.
func (c *Client) SaveWSTicket(ctx context.Context, ticket string, session account.AuthClaims, ttl time.Duration) error {
	value := session.UserID.String() + ":" + session.SessionID.String()
	return c.RDB.Set(ctx, wsTicketKey(ticket), value, ttl).Err()
}

// ConsumeWSTicket atomically fetches and deletes a one-time WebSocket ticket.
func (c *Client) ConsumeWSTicket(ctx context.Context, ticket string) (account.AuthClaims, error) {
	raw, err := c.RDB.GetDel(ctx, wsTicketKey(ticket)).Result()
	if errors.Is(err, goredis.Nil) {
		return account.AuthClaims{}, domain.ErrUnauthorized
	}
	if err != nil {
		return account.AuthClaims{}, err
	}
	user, session, _ := strings.Cut(raw, ":")
	userID, userErr := id.Parse(user)
	sessionID, sessionErr := id.Parse(session)
	if userErr != nil || sessionErr != nil {
		return account.AuthClaims{}, domain.ErrUnauthorized
	}
	return account.AuthClaims{UserID: userID, SessionID: sessionID}, nil
}

// PublishEvent publishes a canonical real-time event to all active WebSocket connections of event.UserID.
func (c *Client) PublishEvent(ctx context.Context, evt domain.Event) error {
	if evt.UserID == uuid.Nil {
		return nil
	}
	if evt.ID == "" {
		evt.ID = "evt_" + id.New().String()
	}
	if evt.TS.IsZero() {
		evt.TS = time.Now().UTC()
	}
	payload, err := json.Marshal(evt)
	if err != nil {
		return fmt.Errorf("marshal event: %w", err)
	}
	return c.RDB.Publish(ctx, userEventChannel(evt.UserID), payload).Err()
}

// SubscribeUserEvents subscribes to the Pub/Sub channel for a single user.
func (c *Client) SubscribeUserEvents(ctx context.Context, userID uuid.UUID) *goredis.PubSub {
	return c.RDB.Subscribe(ctx, userEventChannel(userID))
}

// SetAssistantStatus updates the ephemeral typing/running_tool/compacting indicator and broadcasts it.
func (c *Client) SetAssistantStatus(ctx context.Context, userID, assistantID uuid.UUID, status domain.AssistantStatus, detail string) error {
	val, _ := json.Marshal(map[string]any{
		"status": status,
		"detail": detail,
		"ts":     time.Now().UTC(),
	})
	ttl := 2 * time.Minute
	if status == domain.StatusIdle {
		ttl = 10 * time.Minute
	}
	if err := c.RDB.Set(ctx, assistantStatusKey(assistantID), val, ttl).Err(); err != nil {
		return err
	}
	return c.PublishEvent(ctx, domain.Event{
		Type:        domain.EventAssistantStatus,
		UserID:      userID,
		AssistantID: assistantID,
		Data: map[string]any{
			"status": status,
			"detail": detail,
		},
	})
}

// GetAssistantStatus returns the current ephemeral assistant status, defaulting to idle.
func (c *Client) GetAssistantStatus(ctx context.Context, assistantID uuid.UUID) domain.AssistantStatus {
	raw, err := c.RDB.Get(ctx, assistantStatusKey(assistantID)).Bytes()
	if err != nil {
		return domain.StatusIdle
	}
	return decodeAssistantStatus(raw)
}

// GetAssistantStatuses reads all requested states in one Redis round trip.
func (c *Client) GetAssistantStatuses(ctx context.Context, assistantIDs []uuid.UUID) map[uuid.UUID]domain.AssistantStatus {
	if len(assistantIDs) == 0 {
		return nil
	}
	keys := make([]string, 0, len(assistantIDs))
	for _, assistantID := range assistantIDs {
		keys = append(keys, assistantStatusKey(assistantID))
	}
	values, err := c.RDB.MGet(ctx, keys...).Result()
	if err != nil {
		return nil
	}
	statuses := make(map[uuid.UUID]domain.AssistantStatus, len(assistantIDs))
	for i, value := range values {
		if raw, ok := value.(string); ok {
			statuses[assistantIDs[i]] = decodeAssistantStatus([]byte(raw))
		}
	}
	return statuses
}

func decodeAssistantStatus(raw []byte) domain.AssistantStatus {
	var parsed struct {
		Status domain.AssistantStatus `json:"status"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || parsed.Status == "" {
		return domain.StatusIdle
	}
	return parsed.Status
}

// HasActiveConnections reports whether the user currently has any live WebSocket session.
func (c *Client) HasActiveConnections(ctx context.Context, userID uuid.UUID) bool {
	channel := userEventChannel(userID)
	counts, err := c.RDB.PubSubNumSub(ctx, channel).Result()
	return err == nil && counts[channel] > 0
}

// RiskPolicyChannel is the Redis Pub/Sub channel used to broadcast risk policy version bumps.
const RiskPolicyChannel = "yuki:risk:policy:v1"

// PublishRiskPolicyVersion broadcasts a newly dispatched risk policy version to all nodes.
func (c *Client) PublishRiskPolicyVersion(ctx context.Context, version int64) error {
	if c == nil || c.RDB == nil {
		return nil
	}
	return c.RDB.Publish(ctx, RiskPolicyChannel, strconv.FormatInt(version, 10)).Err()
}

// SubscribeRiskPolicy subscribes to risk policy update notifications.
func (c *Client) SubscribeRiskPolicy(ctx context.Context) *goredis.PubSub {
	return c.RDB.Subscribe(ctx, RiskPolicyChannel)
}

// GetCachedBytes retrieves cached raw bytes (used for Tavily responses and hot RustFS Base64 hydration).
func (c *Client) GetCachedBytes(ctx context.Context, key string) ([]byte, bool, error) {
	b, err := c.RDB.Get(ctx, key).Bytes()
	if errors.Is(err, goredis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return b, true, nil
}

// SetCachedBytes stores bytes in Redis with a TTL.
func (c *Client) SetCachedBytes(ctx context.Context, key string, data []byte, ttl time.Duration) error {
	return c.RDB.Set(ctx, key, data, ttl).Err()
}
