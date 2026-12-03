package redis

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/AspirinMX/yuki/internal/core/proactive"
)

func proactiveDailyKey(userID uuid.UUID, localDay string) string {
	return "proactive:user:" + userID.String() + ":day:" + localDay
}

func proactiveLastKey(userID uuid.UUID, kind proactive.Kind) string {
	return "proactive:user:" + userID.String() + ":last:" + string(kind)
}

func proactiveSeenNewsKey(userID uuid.UUID) string {
	return "proactive:user:" + userID.String() + ":seen_news"
}

// GetDailyCount returns how many proactive outreaches have already been sent to a user today.
func (c *Client) GetDailyCount(ctx context.Context, userID uuid.UUID, localDay string) (int, error) {
	val, err := c.RDB.Get(ctx, proactiveDailyKey(userID, localDay)).Int()
	if errors.Is(err, goredis.Nil) {
		return 0, nil
	}
	return val, err
}

// IncrDailyCount increments a user's daily proactive outreach counter.
func (c *Client) IncrDailyCount(ctx context.Context, userID uuid.UUID, localDay string, ttl time.Duration) error {
	key := proactiveDailyKey(userID, localDay)
	pipe := c.RDB.Pipeline()
	pipe.Incr(ctx, key)
	pipe.Expire(ctx, key, ttl)
	_, err := pipe.Exec(ctx)
	return err
}

// GetLastTriggeredAt returns the last timestamp a proactive kind fired for a user.
func (c *Client) GetLastTriggeredAt(ctx context.Context, userID uuid.UUID, kind proactive.Kind) (time.Time, bool, error) {
	raw, err := c.RDB.Get(ctx, proactiveLastKey(userID, kind)).Result()
	if errors.Is(err, goredis.Nil) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	sec, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return time.Time{}, false, nil
	}
	return time.Unix(sec, 0).UTC(), true, nil
}

// SetLastTriggeredAt records the last proactive dispatch timestamp for cooldown checks.
func (c *Client) SetLastTriggeredAt(ctx context.Context, userID uuid.UUID, kind proactive.Kind, at time.Time, ttl time.Duration) error {
	return c.RDB.Set(ctx, proactiveLastKey(userID, kind), strconv.FormatInt(at.UTC().Unix(), 10), ttl).Err()
}

// FilterUnseenNewsKeys checks which candidate news dedup keys have NOT yet been offered to a user.
func (c *Client) FilterUnseenNewsKeys(ctx context.Context, userID uuid.UUID, keys []string) (map[string]bool, error) {
	unseen := make(map[string]bool, len(keys))
	if len(keys) == 0 {
		return unseen, nil
	}
	members := make([]any, len(keys))
	for i, k := range keys {
		members[i] = k
	}
	flags, err := c.RDB.SMIsMember(ctx, proactiveSeenNewsKey(userID), members...).Result()
	if err != nil {
		return nil, err
	}
	for i, k := range keys {
		if i < len(flags) && !flags[i] {
			unseen[k] = true
		}
	}
	return unseen, nil
}

// MarkNewsKeysSeen records offered/shared news keys in a bounded Redis set so the user never sees duplicates.
func (c *Client) MarkNewsKeysSeen(ctx context.Context, userID uuid.UUID, keys []string, ttl time.Duration) error {
	if len(keys) == 0 {
		return nil
	}
	members := make([]any, len(keys))
	for i, k := range keys {
		members[i] = k
	}
	key := proactiveSeenNewsKey(userID)
	pipe := c.RDB.Pipeline()
	pipe.SAdd(ctx, key, members...)
	pipe.Expire(ctx, key, ttl)
	_, err := pipe.Exec(ctx)
	return err
}
