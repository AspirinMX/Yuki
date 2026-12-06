package mcp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

var (
	errDifferentOrigin = errors.New("MCP requests must stay on the configured origin")
	errNonPublicPeer   = errors.New("MCP endpoint must resolve to a public IP address")
)

// NewHTTPClient keeps MCP requests and session headers on the origin selected by the configuration.
func NewHTTPClient(endpoint *url.URL, timeout time.Duration, transport http.RoundTripper) *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{
		Timeout:   timeout,
		Jar:       jar,
		Transport: &originTransport{endpoint: *endpoint, base: transport},
	}
}

type originTransport struct {
	endpoint url.URL
	base     http.RoundTripper
}

func (t *originTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.EqualFold(t.endpoint.Scheme, req.URL.Scheme) ||
		!strings.EqualFold(t.endpoint.Hostname(), req.URL.Hostname()) ||
		originPort(&t.endpoint) != originPort(req.URL) {
		return nil, errDifferentOrigin
	}
	return t.base.RoundTrip(req)
}

func originPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

var publicTransport = func() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// A proxy can resolve and connect to the endpoint outside the dialer's address check.
	transport.Proxy = nil
	dialer := &net.Dialer{
		Timeout:        30 * time.Second,
		KeepAlive:      30 * time.Second,
		ControlContext: requirePublicPeer,
	}
	transport.DialContext = dialer.DialContext
	return transport
}()

// The dialer supplies the resolved address for each socket, including IPv4 and IPv6 fallback attempts.
func requirePublicPeer(_ context.Context, _ string, address string, _ syscall.RawConn) error {
	peer, err := netip.ParseAddrPort(address)
	if err != nil || !isPublicIP(peer.Addr()) {
		return errNonPublicPeer
	}
	return nil
}

var globalIPv6 = netip.MustParsePrefix("2000::/3")

// IsGlobalUnicast also accepts several special-use ranges. Keep these off the user MCP network.
var specialUsePrefixes = [...]netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func isPublicIP(addr netip.Addr) bool {
	if addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || (addr.Is6() && !globalIPv6.Contains(addr)) {
		return false
	}
	for _, prefix := range specialUsePrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}
