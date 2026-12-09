package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"
)

type fakeBridge struct {
	mu        sync.Mutex
	injected  []string
	clipboard string
}

func (f *fakeBridge) InjectText(_ context.Context, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.injected = append(f.injected, text)
	f.clipboard = text
	return nil
}

func (f *fakeBridge) SetClipboard(_ context.Context, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clipboard = text
	return nil
}

func (f *fakeBridge) GetClipboard(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clipboard, nil
}

func TestHealthz(t *testing.T) {
	srv := NewServer("127.0.0.1:5900", &fakeBridge{}, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/healthz")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.JSONEq(t, `{"status":"ok"}`, string(body))
}

func TestRFBBridgeBidirectionalTCPProxy(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()

	// Mock RFB server: send RFB 003.008 banner, then echo client bytes.
	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("RFB 003.008\n"))
		_, _ = io.Copy(conn, conn)
	}()

	srv := NewServer(ln.Addr().String(), &fakeBridge{}, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/rfb"
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		Subprotocols: []string{"binary"},
	})
	require.NoError(t, err)
	defer conn.Close(websocket.StatusNormalClosure, "")

	msgType, banner, err := conn.Read(ctx)
	require.NoError(t, err)
	require.Equal(t, websocket.MessageBinary, msgType)
	require.Equal(t, []byte("RFB 003.008\n"), banner)

	clientPayload := []byte{0x04, 0x01, 0x00, 0x00, 0x00, 0x00, 0xff, 0x0d}
	require.NoError(t, conn.Write(ctx, websocket.MessageBinary, clientPayload))

	msgType, echoed, err := conn.Read(ctx)
	require.NoError(t, err)
	require.Equal(t, websocket.MessageBinary, msgType)
	require.Equal(t, clientPayload, echoed)
}

func TestControlWebSocketTextInjectionAndClipboardSync(t *testing.T) {
	bridge := &fakeBridge{}
	srv := NewServer("127.0.0.1:5900", bridge, nil)
	srv.pollInterval = 40 * time.Millisecond
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/control"
	conn, _, err := websocket.Dial(ctx, wsURL, nil)
	require.NoError(t, err)
	defer conn.Close(websocket.StatusNormalClosure, "")

	// 1. Ping -> Pong
	require.NoError(t, conn.Write(ctx, websocket.MessageText, []byte(`{"type":"ping"}`)))
	_, raw, err := conn.Read(ctx)
	require.NoError(t, err)
	var out controlOutbound
	require.NoError(t, json.Unmarshal(raw, &out))
	require.Equal(t, "pong", out.Type)

	// 2. UTF-8 / Chinese text injection
	require.NoError(t, conn.Write(ctx, websocket.MessageText, []byte(`{"type":"inject_text","text":"你好 Yuki 🚀"}`)))
	_, raw, err = conn.Read(ctx)
	require.NoError(t, err)
	out = controlOutbound{}
	require.NoError(t, json.Unmarshal(raw, &out))
	require.Equal(t, "inject_text_ack", out.Type)
	require.NotNil(t, out.OK)
	require.True(t, *out.OK)

	bridge.mu.Lock()
	require.Equal(t, []string{"你好 Yuki 🚀"}, bridge.injected)
	bridge.mu.Unlock()

	// 3. Remote clipboard update pushed to client by poller
	bridge.mu.Lock()
	bridge.clipboard = "copied from remote desktop"
	bridge.mu.Unlock()

	_, raw, err = conn.Read(ctx)
	require.NoError(t, err)
	out = controlOutbound{}
	require.NoError(t, json.Unmarshal(raw, &out))
	require.Equal(t, "clipboard_changed", out.Type)
	require.Equal(t, "copied from remote desktop", out.Text)
}
