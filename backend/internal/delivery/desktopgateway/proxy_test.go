package desktopgateway

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/desktop"
)

type fakeResolver struct {
	target desktop.ProxyTarget
	host   string
	err    error
}

func (f fakeResolver) ResolveViewer(context.Context, string) (desktop.ProxyTarget, error) {
	return f.target, f.err
}
func (f fakeResolver) Host(string, int) string { return f.host }

func TestDirectorInjectsTrafficTokenAndHost(t *testing.T) {
	p := New(fakeResolver{host: "6080-sbx.e2b.app"}, nil)
	req := httptest.NewRequest(http.MethodGet, "http://yuki/api/v1/desktop/token/ws/rfb", nil)
	req = req.WithContext(desktop.WithProxyTarget(req.Context(), desktop.ProxyTarget{ExternalID: "sbx", TrafficToken: "traffic-token"}))
	p.director(req)
	require.Equal(t, "https", req.URL.Scheme)
	require.Equal(t, "6080-sbx.e2b.app", req.URL.Host)
	require.Equal(t, "6080-sbx.e2b.app", req.Host)
	require.Equal(t, "traffic-token", req.Header.Get("e2b-traffic-access-token"))
}

func TestHandleProxiesAllowedPathsAndInjectsHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var gotPath, gotToken string
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotToken = r.Header.Get("e2b-traffic-access-token")
		_, _ = io.WriteString(w, "desktopd-ok")
	}))
	defer upstream.Close()
	u, err := url.Parse(upstream.URL)
	require.NoError(t, err)

	p := New(fakeResolver{
		target: desktop.ProxyTarget{ExternalID: "sbx", TrafficToken: "traffic-token"},
		host:   u.Host,
	}, nil)
	p.rp.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}

	r := gin.New()
	r.GET("/api/v1/desktop/:ticket/*path", p.Handle)
	server := httptest.NewServer(r)
	defer server.Close()
	resp, err := server.Client().Get(server.URL + "/api/v1/desktop/ticket/ws/rfb")
	require.NoError(t, err)
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "/ws/rfb", gotPath)
	require.Equal(t, "traffic-token", gotToken)
	require.Equal(t, "desktopd-ok", string(body))
	require.True(t, strings.Contains(resp.Header.Get("Cache-Control"), "no-store"))

	// Disallowed legacy paths (e.g. /vnc.html) must be rejected with 404.
	respBad, err := server.Client().Get(server.URL + "/api/v1/desktop/ticket/vnc.html")
	require.NoError(t, err)
	defer respBad.Body.Close()
	require.Equal(t, http.StatusNotFound, respBad.StatusCode)
}

func TestHandleRejectsInvalidTicket(t *testing.T) {
	gin.SetMode(gin.TestMode)
	p := New(fakeResolver{err: errors.New("invalid ticket")}, nil)
	r := gin.New()
	r.GET("/api/v1/desktop/:ticket/*path", p.Handle)
	req := httptest.NewRequest(http.MethodGet, "http://yuki/api/v1/desktop/bad/ws/rfb", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusForbidden, w.Code)
}
