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
