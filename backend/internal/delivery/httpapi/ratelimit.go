package httpapi

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/account"
)

// RateLimitStore is the storage contract for distributed (Redis) or in-memory rate limiting.
type RateLimitStore interface {
	AllowRateLimit(ctx context.Context, key string, limit int, window time.Duration) (allowed bool, remaining int, retryAfter time.Duration, err error)
	GetRateLimitCount(ctx context.Context, key string) (count int, ttl time.Duration, err error)
	ResetRateLimit(ctx context.Context, key string) error
}

type memoryBucket struct {
	count     int
	expiresAt time.Time
}

// MemoryRateLimitStore is a thread-safe in-memory fallback used in tests or when Redis is unavailable.
type MemoryRateLimitStore struct {
	mu      sync.Mutex
	buckets map[string]memoryBucket
	nowFn   func() time.Time
}

// NewMemoryRateLimitStore creates an in-memory fixed-window rate limit store.
func NewMemoryRateLimitStore() *MemoryRateLimitStore {
	return &MemoryRateLimitStore{
		buckets: make(map[string]memoryBucket),
		nowFn:   time.Now,
	}
}

func (m *MemoryRateLimitStore) now() time.Time {
	if m.nowFn != nil {
		return m.nowFn()
	}
	return time.Now()
}

func (m *MemoryRateLimitStore) AllowRateLimit(_ context.Context, key string, limit int, window time.Duration) (bool, int, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	if len(m.buckets) > 4096 {
		for k, b := range m.buckets {
			if !now.Before(b.expiresAt) {
				delete(m.buckets, k)
			}
		}
	}

	b, ok := m.buckets[key]
	if !ok || !now.Before(b.expiresAt) {
		b = memoryBucket{count: 0, expiresAt: now.Add(window)}
	}
	b.count++
	m.buckets[key] = b

	if b.count > limit {
		retry := b.expiresAt.Sub(now)
		if retry < time.Second {
			retry = time.Second
		}
		return false, 0, retry, nil
	}
	return true, limit - b.count, 0, nil
}

func (m *MemoryRateLimitStore) GetRateLimitCount(_ context.Context, key string) (int, time.Duration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := m.now()
	b, ok := m.buckets[key]
	if !ok || !now.Before(b.expiresAt) {
		delete(m.buckets, key)
		return 0, 0, nil
	}
	return b.count, b.expiresAt.Sub(now), nil
}

func (m *MemoryRateLimitStore) ResetRateLimit(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.buckets, key)
	return nil
}

// RateLimiter constructs Gin middlewares backed by a primary store (Redis) with automatic in-memory fallback.
type RateLimiter struct {
	primary  RateLimitStore
	fallback *MemoryRateLimitStore
}

// NewRateLimiter creates a RateLimiter. If primary is nil, all checks use the in-memory store.
func NewRateLimiter(primary RateLimitStore) *RateLimiter {
	return &RateLimiter{
		primary:  primary,
		fallback: NewMemoryRateLimitStore(),
	}
}

func (rl *RateLimiter) allow(ctx context.Context, key string, limit int, window time.Duration) (bool, int, time.Duration) {
	if rl.primary != nil {
		allowed, remaining, retryAfter, err := rl.primary.AllowRateLimit(ctx, key, limit, window)
		if err == nil {
			return allowed, remaining, retryAfter
		}
	}
	allowed, remaining, retryAfter, _ := rl.fallback.AllowRateLimit(ctx, key, limit, window)
	return allowed, remaining, retryAfter
}

func (rl *RateLimiter) getCount(ctx context.Context, key string) (int, time.Duration) {
	if rl.primary != nil {
		count, ttl, err := rl.primary.GetRateLimitCount(ctx, key)
		if err == nil {
			return count, ttl
		}
	}
	count, ttl, _ := rl.fallback.GetRateLimitCount(ctx, key)
	return count, ttl
}

func (rl *RateLimiter) reset(ctx context.Context, key string) {
	if rl.primary != nil {
		_ = rl.primary.ResetRateLimit(ctx, key)
	}
	_ = rl.fallback.ResetRateLimit(ctx, key)
}

func writeRateLimited(c *gin.Context, retryAfter time.Duration, message string) {
	secs := int(math.Ceil(retryAfter.Seconds()))
	if secs < 1 {
		secs = 1
	}
	c.Header("Retry-After", strconv.Itoa(secs))
	c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
		"code":  "rate_limited",
		"error": message,
	})
}

// LimitByIP enforces a per-client-IP request quota over the given window.
func (rl *RateLimiter) LimitByIP(scope string, limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := "ip:" + scope + ":" + c.ClientIP()
		allowed, remaining, retryAfter := rl.allow(c.Request.Context(), key, limit, window)
		c.Header("X-RateLimit-Limit", strconv.Itoa(limit))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(remaining))
		if !allowed {
			writeRateLimited(c, retryAfter, "too many requests, please retry later")
			return
		}
		c.Next()
	}
}

// LimitByUser enforces a per-authenticated-user quota (falling back to IP if unauthenticated).
func (rl *RateLimiter) LimitByUser(scope string, limit int, window time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		subject := "ip:" + c.ClientIP()
		if v, exists := c.Get(claimsContextKey); exists {
			if claims, ok := v.(account.AuthClaims); ok && claims.UserID.String() != "" {
				subject = "u:" + claims.UserID.String()
			}
		}
		key := "user:" + scope + ":" + subject
		allowed, remaining, retryAfter := rl.allow(c.Request.Context(), key, limit, window)
		c.Header("X-RateLimit-Limit", strconv.Itoa(limit))
		c.Header("X-RateLimit-Remaining", strconv.Itoa(remaining))
		if !allowed {
			writeRateLimited(c, retryAfter, "too many requests, please retry later")
			return
		}
		c.Next()
	}
}

// LoginFailureGuard enforces temporary lockout after repeated 401 authentication failures
// from the same client IP, clearing the failure streak upon a successful 200 login.
func (rl *RateLimiter) LoginFailureGuard(scope string, maxFailures int, lockWindow time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		key := "authfail:" + scope + ":" + c.ClientIP()
		count, ttl := rl.getCount(c.Request.Context(), key)
		if count >= maxFailures {
			writeRateLimited(c, ttl, "too many failed authentication attempts, please try again later")
			return
		}
		c.Next()
		status := c.Writer.Status()
		switch {
		case status == http.StatusUnauthorized:
			_, _, _ = rl.allow(c.Request.Context(), key, maxFailures, lockWindow)
		case status >= 200 && status < 300:
			rl.reset(c.Request.Context(), key)
		}
	}
}
