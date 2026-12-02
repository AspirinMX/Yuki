package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	adapterredis "github.com/AspirinMX/yuki/internal/adapter/redis"
	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/pkg/id"
)

// Hub manages client-facing WebSocket connections (frontend/app) bridged to Redis Pub/Sub.
// Note: This WebSocket gateway serves Yuki clients only; upstream OpenAI strictly uses HTTP SSE.
type Hub struct {
	accounts *account.Service
	chat     *chat.Service
	redis    *adapterredis.Client
	logger   *slog.Logger
	origins  []string
}

// NewHub builds a client WebSocket Hub.
func NewHub(accounts *account.Service, chatSvc *chat.Service, rdb *adapterredis.Client, logger *slog.Logger, origins []string) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hub{
		accounts: accounts,
		chat:     chatSvc,
		redis:    rdb,
		logger:   logger,
		origins:  origins,
	}
}

type clientFrame struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// HandleWS upgrades GET /api/v1/ws?ticket=... into a multiplexed user event WebSocket.
func (h *Hub) HandleWS(c *gin.Context) {
	ticket := c.Query("ticket")
	userID, err := h.accounts.ConsumeWSTicket(c.Request.Context(), ticket)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired ws ticket"})
		return
	}

	acceptOpts := &websocket.AcceptOptions{
		InsecureSkipVerify: true, // Origin already validated by CORS/auth ticket
	}
	conn, err := websocket.Accept(c.Writer, c.Request, acceptOpts)
	if err != nil {
		h.logger.Warn("ws accept failed", "user_id", userID, "error", err)
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "closing")

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()

	if h.redis != nil {
		_ = h.redis.IncrUserConnections(ctx, userID)
		defer func() {
			_ = h.redis.DecrUserConnections(context.Background(), userID)
		}()
	}

	writeCh := make(chan []byte, 64)

	// Writer goroutine serializes all outbound frames.
	go func() {
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case msg, ok := <-writeCh:
				if !ok {
					return
				}
				wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
				err := conn.Write(wctx, websocket.MessageText, msg)
				wcancel()
				if err != nil {
					return
				}
			}
		}
	}()

	// Redis Pub/Sub subscriber forwarding user-scoped events to this socket.
	if h.redis != nil {
		pubsub := h.redis.SubscribeUserEvents(ctx, userID)
		defer pubsub.Close()
		go func() {
			defer cancel()
			ch := pubsub.Channel()
			for {
				select {
				case <-ctx.Done():
					return
				case msg, ok := <-ch:
					if !ok {
						return
					}
					select {
					case writeCh <- []byte(msg.Payload):
					default:
						h.logger.Warn("ws client send buffer full, dropping frame", "user_id", userID)
					}
				}
			}
		}()
	}

	// Reader loop handles client ping & ack_read commands.
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var frame clientFrame
		if err := json.Unmarshal(data, &frame); err != nil {
			continue
		}
		switch frame.Type {
		case "ping":
			pong, _ := json.Marshal(map[string]any{
				"id":   "evt_" + id.New().String(),
				"type": "pong",
				"ts":   time.Now().UTC(),
				"data": map[string]any{},
			})
			select {
			case writeCh <- pong:
			default:
			}
		case "ack_read":
			var req struct {
				AssistantID uuid.UUID `json:"assistant_id"`
				LastReadSeq int64     `json:"last_read_seq"`
			}
			if err := json.Unmarshal(frame.Data, &req); err == nil && req.AssistantID != uuid.Nil {
				_, _, _ = h.chat.MarkRead(ctx, userID, req.AssistantID, req.LastReadSeq)
			}
		}
	}
}
