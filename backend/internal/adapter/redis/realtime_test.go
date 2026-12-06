package redis_test

import (
	"context"
	"os"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	adapterredis "github.com/AspirinMX/yuki/internal/adapter/redis"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

type statusReadCounter struct{ reads atomic.Int32 }

func (*statusReadCounter) DialHook(next goredis.DialHook) goredis.DialHook { return next }

func (*statusReadCounter) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}

func (c *statusReadCounter) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		if cmd.Name() == "get" || cmd.Name() == "mget" {
			c.reads.Add(1)
		}
		return next(ctx, cmd)
	}
}

func TestAssistantStatusesUseOneRead(t *testing.T) {
	addr := os.Getenv("YUKI_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("set YUKI_TEST_REDIS_ADDR to a disposable Redis server")
	}
	ctx := t.Context()
	client, err := adapterredis.Open(ctx, addr, "", 0)
	require.NoError(t, err)
	defer client.Close()
	counter := &statusReadCounter{}
	client.RDB.AddHook(counter)

	first, second, missing := id.New(), id.New(), id.New()
	require.NoError(t, client.SetAssistantStatus(ctx, id.New(), first, domain.StatusTyping, ""))
	require.NoError(t, client.SetAssistantStatus(ctx, id.New(), second, domain.StatusCompacting, ""))
	statuses := client.GetAssistantStatuses(ctx, []uuid.UUID{missing, second, first})
	require.Equal(t, domain.StatusTyping, statuses[first])
	require.Equal(t, domain.StatusCompacting, statuses[second])
	require.NotContains(t, statuses, missing)
	require.EqualValues(t, 1, counter.reads.Load())
	require.Empty(t, client.GetAssistantStatuses(ctx, nil))
	require.EqualValues(t, 1, counter.reads.Load())
}
