package redis

import (
	"context"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

var rateLimitIncrScript = goredis.NewScript(`
local current = redis.call("INCR", KEYS[1])
local ttl = redis.call("PTTL", KEYS[1])
if current == 1 or ttl < 0 then
	redis.call("PEXPIRE", KEYS[1], ARGV[1])
	ttl = tonumber(ARGV[1])
end
return {current, ttl}
`)

// AllowRateLimit executes an atomic fixed-window counter check in Redis.
// Returns whether the request is allowed, remaining quota, retryAfter when denied, and any Redis error.
func (c *Client) AllowRateLimit(ctx context.Context, key string, limit int, window time.Duration) (bool, int, time.Duration, error) {
	if c == nil || c.RDB == nil {
		return true, limit, 0, nil
	}
	res, err := rateLimitIncrScript.Run(ctx, c.RDB, []string{"yuki:rl:" + key}, window.Milliseconds()).Int64Slice()
	if err != nil {
		return false, 0, 0, err
	}
	if len(res) < 2 {
		return true, limit, 0, nil
	}
	count := int(res[0])
	ttlMs := res[1]
	if ttlMs < 1000 {
		ttlMs = 1000
	}
	if count > limit {
		return false, 0, time.Duration(ttlMs) * time.Millisecond, nil
	}
	remaining := limit - count
	if remaining < 0 {
		remaining = 0
	}
	return true, remaining, 0, nil
}

// GetRateLimitCount reads the current counter and remaining TTL without incrementing it.
func (c *Client) GetRateLimitCount(ctx context.Context, key string) (int, time.Duration, error) {
	if c == nil || c.RDB == nil {
		return 0, 0, nil
	}
	fullKey := "yuki:rl:" + key
	pipe := c.RDB.Pipeline()
	valCmd := pipe.Get(ctx, fullKey)
	ttlCmd := pipe.PTTL(ctx, fullKey)
	_, err := pipe.Exec(ctx)
	if err != nil && err != goredis.Nil {
		return 0, 0, err
	}
	count, convErr := valCmd.Int()
	if convErr != nil {
		return 0, 0, nil
	}
	ttl := ttlCmd.Val()
	if ttl < 0 {
		ttl = 0
	}
	return count, ttl, nil
}

// ResetRateLimit deletes a rate-limit or auth-failure counter key.
func (c *Client) ResetRateLimit(ctx context.Context, key string) error {
	if c == nil || c.RDB == nil {
		return nil
	}
	return c.RDB.Del(ctx, "yuki:rl:"+key).Err()
}
