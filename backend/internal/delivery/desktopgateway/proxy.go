// Package desktopgateway proxies noVNC HTTP and WebSocket traffic from a
// short-lived Yuki ticket to E2B, injecting the E2B traffic token server-side.
package desktopgateway

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/desktop"
)

// Resolver resolves viewer tickets and E2B hosts.
type Resolver interface {
	ResolveViewer(ctx context.Context, token string) (desktop.ProxyTarget, error)
	Host(externalID string, port int) string
}

// Proxy serves the ticket-authenticated noVNC gateway.
type Proxy struct {
	svc    Resolver
	logger *slog.Logger
	rp     *httputil.ReverseProxy
}

// New constructs the gateway.
func New(svc Resolver, logger *slog.Logger) *Proxy {
	if logger == nil {
		logger = slog.Default()
	}
	p := &Proxy{svc: svc, logger: logger}
	p.rp = &httputil.ReverseProxy{
		Director:       p.director,
		ModifyResponse: p.modifyResponse,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			logger.Warn("desktop_gateway_error", "path", r.URL.Path, "error", err)
			http.Error(w, "desktop upstream unavailable", http.StatusBadGateway)
		},
	}
	return p
}

// Handle is a Gin handler for /api/v1/desktop/:ticket/*path.
func (p *Proxy) Handle(c *gin.Context) {
	token := strings.TrimSpace(c.Param("ticket"))
	if token == "" {
		c.Status(http.StatusNotFound)
		return
	}
	target, err := p.svc.ResolveViewer(c.Request.Context(), token)
	if err != nil {
		c.Status(http.StatusForbidden)
		return
	}
	path := c.Param("path")
	if path == "" {
		path = "/vnc.html"
	}
	host := p.svc.Host(target.ExternalID, 6080)
	c.Request = c.Request.WithContext(desktop.WithProxyTarget(c.Request.Context(), target))
	c.Request.URL.Path = path
	_ = host
	p.rp.ServeHTTP(c.Writer, c.Request)
}

func (p *Proxy) director(r *http.Request) {
	target, ok := desktop.ProxyTargetFromContext(r.Context())
	if !ok {
		return
	}
	host := p.svc.Host(target.ExternalID, 6080)
	r.URL.Scheme = "https"
	r.URL.Host = host
	r.URL.Path = singleJoiningSlash("", r.URL.Path)
	r.Host = host
	r.Header.Set("e2b-traffic-access-token", target.TrafficToken)
	r.Header.Del("Cookie")
	r.Header.Del("Authorization")
}

func (p *Proxy) modifyResponse(resp *http.Response) error {
	resp.Header.Set("Cache-Control", "no-store")
	resp.Header.Del("Set-Cookie")
	return nil
}

func singleJoiningSlash(a, b string) string {
	if strings.HasSuffix(a, "/") && strings.HasPrefix(b, "/") {
		return a + b[1:]
	}
	if !strings.HasSuffix(a, "/") && !strings.HasPrefix(b, "/") {
		return a + "/" + b
	}
	return a + b
}
