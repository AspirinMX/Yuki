package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/account"
)

type failingRateStore struct{}

func (failingRateStore) AllowRateLimit(context.Context, string, int, time.Duration) (bool, int, time.Duration, error) {
	return false, 0, 0, errors.New("redis down")
}
func (failingRateStore) GetRateLimitCount(context.Context, string) (int, time.Duration, error) {
	return 0, 0, errors.New("redis down")
}
func (failingRateStore) ResetRateLimit(context.Context, string) error {
	return errors.New("redis down")
}

func TestRateLimiter_LimitByIP_AndWindowReset(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	store := NewMemoryRateLimitStore()
	store.nowFn = func() time.Time { return now }
	rl := NewRateLimiter(store)

	r := gin.New()
	r.POST("/login", rl.LimitByIP("login", 2, time.Minute), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	doReq := func(ip string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = ip + ":12345"
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	if rec := doReq("1.2.3.4"); rec.Code != http.StatusOK || rec.Header().Get("X-RateLimit-Remaining") != "1" {
		t.Fatalf("req 1 unexpected: status=%d remaining=%q", rec.Code, rec.Header().Get("X-RateLimit-Remaining"))
	}
	if rec := doReq("1.2.3.4"); rec.Code != http.StatusOK || rec.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("req 2 unexpected: status=%d remaining=%q", rec.Code, rec.Header().Get("X-RateLimit-Remaining"))
	}
	rec := doReq("1.2.3.4")
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("req 3 expected 429, got %d", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429")
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["code"] != "rate_limited" {
		t.Fatalf("unexpected 429 body: %s", rec.Body.String())
	}

	// Different IP is unaffected
	if rec2 := doReq("5.6.7.8"); rec2.Code != http.StatusOK {
		t.Fatalf("different IP expected 200, got %d", rec2.Code)
	}

	// Advance past window -> quota resets
	now = now.Add(61 * time.Second)
	if rec3 := doReq("1.2.3.4"); rec3.Code != http.StatusOK {
		t.Fatalf("after window reset expected 200, got %d", rec3.Code)
	}
}

func TestRateLimiter_LimitByUser_IsolatesUsers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rl := NewRateLimiter(NewMemoryRateLimitStore())
	userA := uuid.New()
	userB := uuid.New()

	r := gin.New()
	r.POST("/msg", func(c *gin.Context) {
		uid := userA
		if c.GetHeader("X-User") == "B" {
			uid = userB
		}
		c.Set(claimsContextKey, account.AuthClaims{UserID: uid, Principal: account.PrincipalUser})
		c.Next()
	}, rl.LimitByUser("chat_send", 1, time.Minute), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	reqA1 := httptest.NewRequest(http.MethodPost, "/msg", nil)
	reqA1.Header.Set("X-User", "A")
	recA1 := httptest.NewRecorder()
	r.ServeHTTP(recA1, reqA1)
	if recA1.Code != http.StatusOK {
		t.Fatalf("user A req 1 expected 200, got %d", recA1.Code)
	}

	reqA2 := httptest.NewRequest(http.MethodPost, "/msg", nil)
	reqA2.Header.Set("X-User", "A")
	recA2 := httptest.NewRecorder()
	r.ServeHTTP(recA2, reqA2)
	if recA2.Code != http.StatusTooManyRequests {
		t.Fatalf("user A req 2 expected 429, got %d", recA2.Code)
	}

	reqB1 := httptest.NewRequest(http.MethodPost, "/msg", nil)
	reqB1.Header.Set("X-User", "B")
	recB1 := httptest.NewRecorder()
	r.ServeHTTP(recB1, reqB1)
	if recB1.Code != http.StatusOK {
		t.Fatalf("user B req 1 expected 200, got %d", recB1.Code)
	}
}

func TestRateLimiter_LoginFailureGuard_LocksOutAndResetsOnSuccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rl := NewRateLimiter(NewMemoryRateLimitStore())

	r := gin.New()
	r.POST("/login", rl.LoginFailureGuard("user_login", 3, 15*time.Minute), func(c *gin.Context) {
		if c.GetHeader("X-Pass") == "ok" {
			c.Status(http.StatusOK)
			return
		}
		c.Status(http.StatusUnauthorized)
	})

	send := func(ip, pass string) int {
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = ip + ":9000"
		if pass != "" {
			req.Header.Set("X-Pass", pass)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}

	// 2 failures then 1 success should reset streak
	if code := send("10.0.0.1", ""); code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", code)
	}
	if code := send("10.0.0.1", ""); code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", code)
	}
	if code := send("10.0.0.1", "ok"); code != http.StatusOK {
		t.Fatalf("expected 200, got %d", code)
	}

	// 3 consecutive failures trigger lockout on the 4th attempt (even with valid password)
	for i := 0; i < 3; i++ {
		if code := send("10.0.0.1", ""); code != http.StatusUnauthorized {
			t.Fatalf("fail %d expected 401, got %d", i+1, code)
		}
	}
	if code := send("10.0.0.1", "ok"); code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 lockout after 3 failures, got %d", code)
	}
}

func TestRateLimiter_FallsBackToMemoryWhenPrimaryErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rl := NewRateLimiter(failingRateStore{})

	r := gin.New()
	r.GET("/ping", rl.LimitByIP("ping", 1, time.Minute), func(c *gin.Context) {
		c.Status(http.StatusOK)
	})

	req1 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req1.RemoteAddr = "9.9.9.9:1000"
	rec1 := httptest.NewRecorder()
	r.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first fallback req expected 200, got %d", rec1.Code)
	}

	req2 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req2.RemoteAddr = "9.9.9.9:1000"
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second fallback req expected 429, got %d", rec2.Code)
	}
}
