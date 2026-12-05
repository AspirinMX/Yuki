package sandboxd

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDiscoverBrowserWebSocketFromReadyJSON(t *testing.T) {
	wsURL, err := discoverBrowserWebSocket(context.Background(),
		`{"pid":42,"host":"127.0.0.1","port":41263,"websocket_path":"/devtools/browser"}`, "token")
	require.NoError(t, err)
	require.Equal(t, "ws://127.0.0.1:41263/devtools/browser", wsURL)
}

func TestBrowserProxyURLUsesRemoteDNS(t *testing.T) {
	t.Setenv("SANDBOX_EGRESS_SOCKS5_ADDR", "10.0.0.5")
	t.Setenv("SANDBOX_EGRESS_SOCKS5_PORT", "1080")
	t.Setenv("SANDBOX_EGRESS_SOCKS5_USERNAME", "user")
	t.Setenv("SANDBOX_EGRESS_SOCKS5_PASSWORD", "p@ss")
	require.Equal(t, "socks5h://user:p%40ss@10.0.0.5:1080", browserProxyURL())
}
