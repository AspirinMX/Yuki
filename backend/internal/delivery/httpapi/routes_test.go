package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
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
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/working"
	"github.com/AspirinMX/yuki/internal/core/provider"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
	"github.com/AspirinMX/yuki/internal/delivery/httpapi"
	"github.com/AspirinMX/yuki/pkg/id"
)

var ginParamRe = regexp.MustCompile(`:([a-zA-Z0-9_]+)`)

type nonAdminSessionRepository struct{ account.Repository }

func (nonAdminSessionRepository) GetSessionUserState(context.Context, uuid.UUID, uuid.UUID) (string, string, error) {
	return account.RoleUser, account.StatusActive, nil
}

func TestAllRegisteredRoutesMatchOpenAPISpec(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := httpapi.NewEngine(httpapi.ServerOptions{AppEnv: "test"})
	accSvc := account.NewService(nil, nil, account.Config{JWTSecret: "test-secret-must-be-at-least-16"})
	httpapi.RegisterV1Routes(r, httpapi.RoutesDeps{
		Accounts:      accSvc,
		Chat:          &chat.Service{},
		Agent:         &agent.Engine{},
		WorkingMemory: &working.Service{},
		Episodic:      &episodic.Service{},
		Archive:       &archive.Service{},
		Sandbox:       &sandbox.Service{},
		Audit:         &audit.Service{},
		Risk:          &risk.Service{},
		Providers:     &provider.Service{},
		Media:         &media.Service{},
		MCP:           &agent.MCPService{},
		WSHandler:     func(c *gin.Context) {},
	})

	specPath := filepath.Join("..", "..", "..", "..", "docs", "api", "openapi.yaml")
	rawSpec, err := os.ReadFile(specPath)
	require.NoError(t, err, "docs/api/openapi.yaml must exist")
	specText := string(rawSpec)

	routes := r.Routes()
	require.Greater(t, len(routes), 40)

	for _, rt := range routes {
		openAPIPath := ginParamRe.ReplaceAllString(rt.Path, `{$1}`)
		require.Contains(t, specText, "  "+openAPIPath+":",
			"Gin route %s %s is missing from docs/api/openapi.yaml", rt.Method, rt.Path)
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
		"role": account.RoleAdmin,
		"exp":  time.Now().Add(time.Minute).Unix(),
	}).SignedString([]byte(secret))
	require.NoError(t, err)

	for _, ep := range protected {
		// 1. No Authorization header -> 401 Unauthorized.
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, httptest.NewRequest(ep.method, ep.path, nil))
		require.Equal(t, http.StatusUnauthorized, w1.Code, "unauthed %s %s", ep.method, ep.path)

		// 2. A previously issued admin token cannot override the live role.
		req2 := httptest.NewRequest(ep.method, ep.path, nil)
		req2.Header.Set("Authorization", "Bearer "+strings.TrimSpace(userTok))
		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, req2)
		require.Equal(t, http.StatusForbidden, w2.Code, "non-admin %s %s", ep.method, ep.path)
	}
}
