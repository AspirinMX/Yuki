package ws_test

import (
	"context"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	adapterredis "github.com/AspirinMX/yuki/internal/adapter/redis"
	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/delivery/ws"
	"github.com/AspirinMX/yuki/pkg/id"
)

type activeSessionRepo struct{ account.Repository }

func (activeSessionRepo) GetSessionUserState(context.Context, uuid.UUID, uuid.UUID) (string, string, error) {
	return account.RoleUser, account.StatusActive, nil
}

func TestSocketClosesOnRedisSubscriptionLoss(t *testing.T) {
	addr := os.Getenv("YUKI_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("set YUKI_TEST_REDIS_ADDR to a disposable Redis server")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	rdb, err := adapterredis.Open(ctx, addr, "", 0)
	require.NoError(t, err)
	defer rdb.Close()
	accounts := account.NewService(activeSessionRepo{}, rdb, account.Config{})
	userID := id.New()
	ticket, _, err := accounts.IssueWSTicket(ctx, account.AuthClaims{UserID: userID, SessionID: id.New()})
	require.NoError(t, err)

	hub := ws.NewHub(accounts, nil, rdb, nil, nil)
	engine := gin.New()
	engine.GET("/ws", hub.HandleWS)
	server := httptest.NewServer(engine)
	defer server.Close()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws?ticket="+ticket, nil)
	require.NoError(t, err)
	defer conn.CloseNow()

	require.True(t, rdb.HasActiveConnections(ctx, userID), "the Redis subscription must exist before the WebSocket opens")
	require.NoError(t, rdb.PublishEvent(ctx, domain.Event{UserID: userID, Type: domain.EventMessageCreated}))
	_, body, err := conn.Read(ctx)
	require.NoError(t, err)
	require.Contains(t, string(body), "message.created")

	require.NoError(t, rdb.RDB.ClientKillByFilter(ctx, "TYPE", "pubsub").Err())
	_, _, err = conn.Read(ctx)
	require.Error(t, err)
	require.NoError(t, ctx.Err(), "the server should close the socket before the client deadline")
	require.Eventually(t, func() bool {
		return !rdb.HasActiveConnections(ctx, userID)
	}, time.Second, 20*time.Millisecond)
}
