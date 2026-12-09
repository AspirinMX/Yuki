package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/provider"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/internal/delivery/httpapi"
	"github.com/AspirinMX/yuki/pkg/id"
)

type nonAdminSessionRepository struct{ account.Repository }

func (nonAdminSessionRepository) GetSessionUserState(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return account.StatusActive, nil
}

func (nonAdminSessionRepository) GetAdminSessionState(context.Context, uuid.UUID, uuid.UUID) (string, string, error) {
	return "", "", domain.ErrUnauthorized
}

type refreshRepository struct {
	account.Repository
	sessionErr error
	userErr    error
}

func (r refreshRepository) GetSessionByRefreshHash(context.Context, string) (account.Session, error) {
	return account.Session{ExpiresAt: time.Now().Add(time.Hour)}, r.sessionErr
}

func (r refreshRepository) GetUserByID(context.Context, uuid.UUID) (account.User, error) {
	return account.User{}, r.userErr
}

func TestRefreshDistinguishesLookupFailuresFromInvalidCredentials(t *testing.T) {
	gin.SetMode(gin.TestMode)
	lookupFailure := errors.New("database connection failed")
	for _, tc := range []struct {
		name string
		repo refreshRepository
		want int
	}{
		{"missing session", refreshRepository{sessionErr: domain.ErrNotFound}, http.StatusUnauthorized},
		{"missing account", refreshRepository{userErr: domain.ErrNotFound}, http.StatusUnauthorized},
		{"session lookup failed", refreshRepository{sessionErr: lookupFailure}, http.StatusInternalServerError},
		{"account lookup failed", refreshRepository{userErr: lookupFailure}, http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httpapi.NewEngine(httpapi.ServerOptions{AppEnv: "test"})
			httpapi.RegisterV1Routes(r, httpapi.RoutesDeps{Accounts: account.NewService(tc.repo, nil, account.Config{})})
			req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", strings.NewReader(`{"refresh_token":"test-token"}`))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, tc.want, w.Code)
			require.NotContains(t, w.Body.String(), lookupFailure.Error())
		})
	}
}

func TestAdminRBACRejectsUnauthenticatedAndNonAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)

	const secret = "test-secret-must-be-at-least-16"
	accSvc := account.NewService(nonAdminSessionRepository{}, nil, account.Config{JWTSecret: secret})
	r := httpapi.NewEngine(httpapi.ServerOptions{AppEnv: "test"})
	httpapi.RegisterV1Routes(r, httpapi.RoutesDeps{
		Accounts:  accSvc,
		Chat:      &chat.Service{},
		Agent:     &agent.Engine{},
		Audit:     &audit.Service{},
		Risk:      &risk.Service{},
		Providers: &provider.Service{},
	})

	protected := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/admin/overview"},
		{http.MethodGet, "/api/v1/admin/audit-logs"},
		{http.MethodGet, "/api/v1/admin/risk-policies"},
		{http.MethodPost, "/api/v1/admin/risk-policies/dispatch"},
		{http.MethodGet, "/api/v1/admin/providers"},
		{http.MethodPost, "/api/v1/admin/providers"},
		{http.MethodGet, "/api/v1/admin/models"},
		{http.MethodPost, "/api/v1/admin/models"},
	}

	userTok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":  id.New().String(),
		"sid":  id.New().String(),
		"typ":  account.PrincipalUser,
		"role": account.RoleAdmin,
		"exp":  time.Now().Add(time.Minute).Unix(),
	}).SignedString([]byte(secret))
	require.NoError(t, err)

	for _, ep := range protected {
		// 1. No Authorization header -> 401 Unauthorized.
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, httptest.NewRequest(ep.method, ep.path, nil))
		require.Equal(t, http.StatusUnauthorized, w1.Code, "unauthed %s %s", ep.method, ep.path)

		// 2. An end-user token (even claiming role=admin) cannot access isolated admin endpoints -> 401.
		req2 := httptest.NewRequest(ep.method, ep.path, nil)
		req2.Header.Set("Authorization", "Bearer "+strings.TrimSpace(userTok))
		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, req2)
		require.Equal(t, http.StatusUnauthorized, w2.Code, "user token on %s %s", ep.method, ep.path)
	}
}
