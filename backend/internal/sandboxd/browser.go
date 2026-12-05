package sandboxd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/AspirinMX/yuki/internal/core/sandbox"
)

const playwrightTimeout = 60 * time.Second
const playwrightOutputLimit = 32 * 1024

// BrowserManager runs one unprivileged Playwright process at a time inside this microVM.
type BrowserManager struct {
	cfg          ShellConfig
	script       string
	networkReady string
	slot         chan struct{}
}

func NewBrowserManager(shells *ShellManager, script, networkReady string) *BrowserManager {
	return &BrowserManager{cfg: shells.cfg, script: script, networkReady: networkReady, slot: make(chan struct{}, 1)}
}

func (s *Server) WithBrowser(browser *BrowserManager) *Server {
	s.browser = browser
	return s
}

func (s *Server) handleBrowser(w http.ResponseWriter, r *http.Request) {
	if s.browser == nil || s.authToken == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "sandbox Playwright is not enabled"})
		return
	}
	var in sandbox.PlaywrightRequest
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil || d.Decode(&struct{}{}) != io.EOF ||
		strings.TrimSpace(in.Script) == "" || len(in.Script) > sandbox.MaxPlaywrightScriptBytes {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "provide a Playwright script up to 32 KiB"})
		return
	}
	out, err := s.browser.Run(r.Context(), in.Script)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (m *BrowserManager) Run(ctx context.Context, script string) (sandbox.PlaywrightResult, error) {
	ctx, cancel := context.WithTimeout(ctx, playwrightTimeout)
	defer cancel()
	select {
	case m.slot <- struct{}{}:
		defer func() { <-m.slot }()
	case <-ctx.Done():
		return sandbox.PlaywrightResult{}, ctx.Err()
	}

	if m.cfg.ShellUID <= 0 || m.cfg.ShellGID <= 0 || m.cfg.ShellUID == os.Geteuid() {
		return sandbox.PlaywrightResult{}, errors.New("Playwright requires a separate non-root workspace identity")
	}
	if m.networkReady != "" {
		info, err := os.Stat(m.networkReady)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o222 != 0 ||
			info.Sys().(*syscall.Stat_t).Uid != 0 {
			return sandbox.PlaywrightResult{}, errors.New("sandbox network policy is not ready")
		}
	}

	prefix := "browser-" + randomHex(16)
	// Run the browser as the workspace account through the same shell entrypoint as command execution.
	cmd := exec.CommandContext(ctx, "/bin/bash", "--noprofile", "--norc", "-c", `exec /usr/bin/node "$1"`, "yuki-playwright", m.script)
	cmd.Dir = m.cfg.WorkspaceRoot
	cmd.Env = []string{
		"HOME=/home/workspace",
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"LANG=C.UTF-8",
		"PLAYWRIGHT_BROWSERS_PATH=/opt/yuki-browser/chromium",
		"YUKI_SCREENSHOT_PREFIX=" + prefix,
	}
	cmd.Stdin = strings.NewReader(script)
	var output playwrightOutput
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Credential: workspaceCredential(m.cfg)}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = 2 * time.Second

	err := cmd.Run()
	result := sandbox.PlaywrightResult{Output: output.buffer.String(), Truncated: output.truncated}
	if ctx.Err() != nil {
		return result, fmt.Errorf("Playwright script interrupted: %w", ctx.Err())
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			result.ExitCode = exit.ExitCode()
			return result, nil
		}
		return result, fmt.Errorf("run Playwright as workspace user: %w", err)
	}
	for index := 1; index <= sandbox.MaxPlaywrightScreenshots; index++ {
		name := fmt.Sprintf("%s-%d.png", prefix, index)
		info, err := os.Lstat(filepath.Join(m.cfg.WorkspaceRoot, name))
		if err == nil && info.Mode().IsRegular() {
			result.ScreenshotPaths = append(result.ScreenshotPaths, name)
		}
	}
	return result, nil
}

type playwrightOutput struct {
	buffer    bytes.Buffer
	truncated bool
}

func (o *playwrightOutput) Write(data []byte) (int, error) {
	n := len(data)
	remaining := playwrightOutputLimit - o.buffer.Len()
	if n > remaining {
		o.truncated = true
		data = data[:remaining]
	}
	_, _ = o.buffer.Write(data)
	return n, nil
}
