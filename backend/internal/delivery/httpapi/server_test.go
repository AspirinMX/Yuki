package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/delivery/httpapi"
)

func TestHealthzAndReadyz(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := httpapi.NewEngine(httpapi.ServerOptions{
		AppEnv: "test",
		ReadinessChecks: []httpapi.ReadinessCheck{
			{Name: "postgres", Check: func(ctx context.Context) error { return nil }},
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.NotEmpty(t, w.Header().Get("X-Request-ID"))

	reqReady := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	wReady := httptest.NewRecorder()
	r.ServeHTTP(wReady, reqReady)
	require.Equal(t, http.StatusOK, wReady.Code)

	rDegraded := httpapi.NewEngine(httpapi.ServerOptions{
		AppEnv: "test",
		ReadinessChecks: []httpapi.ReadinessCheck{
			{Name: "postgres", Check: func(ctx context.Context) error { return errors.New("db down") }},
		},
	})
	wDeg := httptest.NewRecorder()
	rDegraded.ServeHTTP(wDeg, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	require.Equal(t, http.StatusServiceUnavailable, wDeg.Code)
}
