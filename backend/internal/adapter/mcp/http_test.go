package mcp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMCPHTTPClientRedirectsStayOnConfiguredOrigin(t *testing.T) {
	endpoint, err := url.Parse("https://mcp.example.com/rpc")
	require.NoError(t, err)
	for _, tc := range []struct {
		name     string
		location string
		allowed  bool
	}{
		{"same origin", "https://mcp.example.com:443/tools", true},
		{"another host", "https://other.example.com/tools", false},
		{"another port", "https://mcp.example.com:444/tools", false},
		{"another scheme", "http://mcp.example.com/tools", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := &redirectTransport{location: tc.location}
			client := NewHTTPClient(endpoint, time.Second, &headerRoundTripper{
				base: base, headers: map[string]string{"Authorization": "Bearer test-token"},
			})
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, endpoint.String(), nil)
			require.NoError(t, err)
			res, err := client.Do(req)
			if !tc.allowed {
				require.ErrorIs(t, err, errDifferentOrigin)
				require.Equal(t, []string{"Bearer test-token"}, base.auth)
				return
			}
			require.NoError(t, err)
			defer res.Body.Close()
			require.Equal(t, http.StatusOK, res.StatusCode)
			require.Equal(t, []string{"Bearer test-token", "Bearer test-token"}, base.auth)
		})
	}
}

type redirectTransport struct {
	location string
	auth     []string
}

func (t *redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.auth = append(t.auth, req.Header.Get("Authorization"))
	res := &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: http.NoBody}
	if len(t.auth) == 1 {
		res.StatusCode = http.StatusTemporaryRedirect
		res.Header.Set("Location", t.location)
	}
	return res, nil
}

func TestMCPPublicTransportChecksResolvedPeer(t *testing.T) {
	client := NewClient(time.Second)
	transport := client.transport.(*http.Transport)
	require.Nil(t, transport.Proxy)
	conn, err := transport.DialContext(t.Context(), "tcp", "127.0.0.1:0")
	if conn != nil {
		defer conn.Close()
	}
	require.ErrorIs(t, err, errNonPublicPeer)

	for _, addr := range []string{"10.0.0.1:443", "100.64.0.1:443", "[::1]:443", "[fc00::1]:443", "[::ffff:127.0.0.1]:443"} {
		require.ErrorIs(t, requirePublicPeer(t.Context(), "tcp", addr, nil), errNonPublicPeer)
	}
	for _, addr := range []string{"8.8.8.8:443", "[2001:4860:4860::8888]:443"} {
		require.NoError(t, requirePublicPeer(t.Context(), "tcp", addr, nil))
	}
}
