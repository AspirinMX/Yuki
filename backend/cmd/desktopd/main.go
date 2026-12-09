package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/coder/websocket"
)

const (
	defaultListenAddr = ":6080"
	defaultVNCAddr    = "127.0.0.1:5900"
	defaultDisplay    = ":0"
	maxRFBReadLimit   = 16 * 1024 * 1024
	maxCtrlReadLimit  = 1 * 1024 * 1024
	maxClipboardBytes = 256 * 1024
)

// TextBridge abstracts X11 clipboard and text injection so control handlers are unit-testable.
type TextBridge interface {
	InjectText(ctx context.Context, text string) error
	SetClipboard(ctx context.Context, text string) error
	GetClipboard(ctx context.Context) (string, error)
}

type x11Bridge struct {
	display string
	mu      sync.Mutex
}

func (b *x11Bridge) env() []string {
	return append(os.Environ(), "DISPLAY="+b.display, "LANG=zh_CN.UTF-8", "LC_ALL=zh_CN.UTF-8")
}

func (b *x11Bridge) SetClipboard(ctx context.Context, text string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.setClipboardLocked(ctx, text)
}

func (b *x11Bridge) setClipboardLocked(ctx context.Context, text string) error {
	if len(text) > maxClipboardBytes {
		text = text[:maxClipboardBytes]
	}
	cmd := exec.CommandContext(ctx, "xclip", "-selection", "clipboard", "-in")
	cmd.Env = b.env()
	cmd.Stdin = strings.NewReader(text)
	// xclip forks a background helper that holds stdout/stderr open unless detached/closed.
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start xclip: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("xclip set: %w", err)
		}
		return nil
	case <-time.After(1500 * time.Millisecond):
		// xclip successfully forked to serve selection requests.
		return nil
	case <-ctx.Done():
		_ = cmd.Process.Kill()
		return ctx.Err()
	}
}

func (b *x11Bridge) GetClipboard(ctx context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cmdCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, "xclip", "-selection", "clipboard", "-out")
	cmd.Env = b.env()
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return "", nil
	}
	out := stdout.String()
	if len(out) > maxClipboardBytes {
		out = out[:maxClipboardBytes]
	}
	return out, nil
}

func (b *x11Bridge) InjectText(ctx context.Context, text string) error {
	if text == "" {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()

	if err := b.setClipboardLocked(ctx, text); err != nil {
		return err
	}
	// Give X11 selection ownership a brief moment to settle before triggering paste.
	select {
	case <-time.After(30 * time.Millisecond):
	case <-ctx.Done():
		return ctx.Err()
	}

	pasteShortcut := "ctrl+v"
	if b.activeWindowIsTerminal(ctx) {
		pasteShortcut = "ctrl+shift+v"
	}

	cmdCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, "xdotool", "key", "--clearmodifiers", pasteShortcut)
	cmd.Env = b.env()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("xdotool paste (%s): %w (%s)", pasteShortcut, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (b *x11Bridge) activeWindowIsTerminal(ctx context.Context) bool {
	cmdCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, "xdotool", "getactivewindow", "getwindowclassname")
	cmd.Env = b.env()
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	cls := strings.ToLower(strings.TrimSpace(string(out)))
	for _, term := range []string{"terminal", "xterm", "urxvt", "alacritty", "kitty", "konsole", "wezterm"} {
		if strings.Contains(cls, term) {
			return true
		}
	}
	return false
}

// Server serves /healthz, /ws/rfb (binary RFB <-> TCP bridge), and /ws/control (UTF-8 input & clipboard).
type Server struct {
	vncAddr      string
	bridge       TextBridge
	pollInterval time.Duration
	logger       *slog.Logger
}

func NewServer(vncAddr string, bridge TextBridge, logger *slog.Logger) *Server {
	if vncAddr == "" {
		vncAddr = defaultVNCAddr
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		vncAddr:      vncAddr,
		bridge:       bridge,
		pollInterval: 1200 * time.Millisecond,
		logger:       logger,
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealthz)
	mux.HandleFunc("/ws/rfb", s.handleRFB)
	mux.HandleFunc("/ws/control", s.handleControl)
	return mux
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) handleRFB(w http.ResponseWriter, r *http.Request) {
	wsConn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
		Subprotocols:       []string{"binary"},
	})
	if err != nil {
		s.logger.Warn("rfb_ws_accept_failed", "error", err)
		return
	}
	wsConn.SetReadLimit(maxRFBReadLimit)

	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tcpConn, err := dialer.DialContext(r.Context(), "tcp", s.vncAddr)
	if err != nil {
		s.logger.Warn("rfb_vnc_dial_failed", "addr", s.vncAddr, "error", err)
		_ = wsConn.Close(websocket.StatusTryAgainLater, "vnc upstream unavailable")
		return
	}
	if tc, ok := tcpConn.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	defer tcpConn.Close()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(2)

	// WS -> VNC TCP
	go func() {
		defer wg.Done()
		defer cancel()
		defer tcpConn.Close()
		for {
			msgType, data, readErr := wsConn.Read(ctx)
			if readErr != nil {
				return
			}
			if msgType != websocket.MessageBinary && msgType != websocket.MessageText {
				continue
			}
			if len(data) == 0 {
				continue
			}
			if _, writeErr := tcpConn.Write(data); writeErr != nil {
				return
			}
		}
	}()

	// VNC TCP -> WS
	go func() {
		defer wg.Done()
		defer cancel()
		buf := make([]byte, 64*1024)
		for {
			n, readErr := tcpConn.Read(buf)
			if n > 0 {
				if writeErr := wsConn.Write(ctx, websocket.MessageBinary, buf[:n]); writeErr != nil {
					return
				}
			}
			if readErr != nil {
				return
			}
		}
	}()

	wg.Wait()
	_ = wsConn.Close(websocket.StatusNormalClosure, "closed")
}

type controlInbound struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

type controlOutbound struct {
	Type    string `json:"type"`
	Text    string `json:"text,omitempty"`
	OK      *bool  `json:"ok,omitempty"`
	Message string `json:"message,omitempty"`
}

func (s *Server) handleControl(w http.ResponseWriter, r *http.Request) {
	wsConn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true,
	})
	if err != nil {
		s.logger.Warn("control_ws_accept_failed", "error", err)
		return
	}
	wsConn.SetReadLimit(maxCtrlReadLimit)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	var writeMu sync.Mutex
	sendJSON := func(msg controlOutbound) error {
		payload, marshalErr := json.Marshal(msg)
		if marshalErr != nil {
			return marshalErr
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		writeCtx, writeCancel := context.WithTimeout(ctx, 5*time.Second)
		defer writeCancel()
		return wsConn.Write(writeCtx, websocket.MessageText, payload)
	}

	var clipMu sync.Mutex
	lastClipboard := ""
	if s.bridge != nil {
		if initial, clipErr := s.bridge.GetClipboard(ctx); clipErr == nil {
			lastClipboard = initial
		}
	}

	// Poll X11 clipboard so copies inside the remote desktop sync back to the mobile app.
	if s.bridge != nil && s.pollInterval > 0 {
		go func() {
			ticker := time.NewTicker(s.pollInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					cur, clipErr := s.bridge.GetClipboard(ctx)
					if clipErr != nil || cur == "" {
						continue
					}
					clipMu.Lock()
					changed := cur != lastClipboard
					if changed {
						lastClipboard = cur
					}
					clipMu.Unlock()
					if changed {
						if err := sendJSON(controlOutbound{Type: "clipboard_changed", Text: cur}); err != nil {
							return
						}
					}
				}
			}
		}()
	}

	for {
		msgType, data, readErr := wsConn.Read(ctx)
		if readErr != nil {
			break
		}
		if msgType != websocket.MessageText && msgType != websocket.MessageBinary {
			continue
		}
		var in controlInbound
		if err := json.Unmarshal(data, &in); err != nil {
			_ = sendJSON(controlOutbound{Type: "error", Message: "invalid json payload"})
			continue
		}

		switch strings.TrimSpace(in.Type) {
		case "ping":
			_ = sendJSON(controlOutbound{Type: "pong"})

		case "inject_text":
			if s.bridge == nil {
				_ = sendJSON(controlOutbound{Type: "error", Message: "text bridge unavailable"})
				continue
			}
			clipMu.Lock()
			lastClipboard = in.Text
			clipMu.Unlock()
			if err := s.bridge.InjectText(ctx, in.Text); err != nil {
				okFalse := false
				_ = sendJSON(controlOutbound{Type: "inject_text_ack", OK: &okFalse, Message: err.Error()})
				continue
			}
			okTrue := true
			_ = sendJSON(controlOutbound{Type: "inject_text_ack", OK: &okTrue})

		case "clipboard_set":
			if s.bridge == nil {
				_ = sendJSON(controlOutbound{Type: "error", Message: "clipboard unavailable"})
				continue
			}
			clipMu.Lock()
			lastClipboard = in.Text
			clipMu.Unlock()
			if err := s.bridge.SetClipboard(ctx, in.Text); err != nil {
				_ = sendJSON(controlOutbound{Type: "error", Message: err.Error()})
			}

		case "clipboard_get":
			if s.bridge == nil {
				continue
			}
			cur, clipErr := s.bridge.GetClipboard(ctx)
			if clipErr != nil {
				_ = sendJSON(controlOutbound{Type: "error", Message: clipErr.Error()})
				continue
			}
			clipMu.Lock()
			lastClipboard = cur
			clipMu.Unlock()
			_ = sendJSON(controlOutbound{Type: "clipboard_changed", Text: cur})

		default:
			_ = sendJSON(controlOutbound{Type: "error", Message: "unsupported control message type"})
		}
	}

	_ = wsConn.Close(websocket.StatusNormalClosure, "closed")
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	listenAddr := envOr("LISTEN_ADDR", defaultListenAddr)
	vncAddr := envOr("VNC_ADDR", defaultVNCAddr)
	display := envOr("DISPLAY", defaultDisplay)

	srv := NewServer(vncAddr, &x11Bridge{display: display}, logger)
	httpSrv := &http.Server{
		Addr:              listenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	logger.Info("yuki_desktopd_listening", "addr", listenAddr, "vnc_addr", vncAddr, "display", display)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, io.EOF) {
		logger.Error("yuki_desktopd_failed", "error", err)
		os.Exit(1)
	}
}
