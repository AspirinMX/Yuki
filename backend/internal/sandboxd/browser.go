package sandboxd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"

	"github.com/AspirinMX/yuki/internal/core/sandbox"
)

const (
	DefaultBrowserUID = 1001
	DefaultBrowserGID = 1001

	browserRuntimeDir     = "/run/yuki-browser"
	browserReadyPrefix    = browserRuntimeDir + "/cdp-"
	browserTimeout        = 60 * time.Second
	browserActionTimeout  = 15 * time.Second
	browserStartupTimeout = 10 * time.Second
	browserOutputLimit    = 32 * 1024
	browserActionOutLimit = 8 * 1024
	maxBrowserScreenshot  = 8 * 1024 * 1024
	browserLogLimit       = 64 * 1024
	browserMaxConnections = 8
)

// BrowserManager owns the single Obscura process for this sandbox and drives it over CDP.
type BrowserManager struct {
	cfg          ShellConfig
	bin          string
	networkReady string
	uid          int
	gid          int
	slot         chan struct{}

	startMu       sync.Mutex
	mu            sync.Mutex
	cmd           *exec.Cmd
	pgid          int
	allocCancel   context.CancelFunc
	browserCancel context.CancelFunc
	browserCtx    context.Context
	watchCancel   context.CancelFunc
	logs          *boundedBuffer
}

// NewBrowserManager creates a manager that launches one Obscura process per sandbox.
func NewBrowserManager(shells *ShellManager, bin, networkReady string, uid, gid int) *BrowserManager {
	if uid <= 0 {
		uid = DefaultBrowserUID
	}
	if gid <= 0 {
		gid = DefaultBrowserGID
	}
	return &BrowserManager{
		cfg:          shells.cfg,
		bin:          bin,
		networkReady: networkReady,
		uid:          uid,
		gid:          gid,
		slot:         make(chan struct{}, 1),
		logs:         &boundedBuffer{max: browserLogLimit},
	}
}

// Close terminates Obscura and its process group.
func (m *BrowserManager) Close() {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.stopLocked()
}

func (m *BrowserManager) stopLocked() {
	m.mu.Lock()
	watchCancel := m.watchCancel
	m.watchCancel = nil
	browserCancel := m.browserCancel
	m.browserCancel = nil
	allocCancel := m.allocCancel
	m.allocCancel = nil
	pgid := m.pgid
	m.pgid = 0
	m.browserCtx = nil
	m.cmd = nil
	m.mu.Unlock()

	if watchCancel != nil {
		watchCancel()
	}
	if browserCancel != nil {
		browserCancel()
	}
	if allocCancel != nil {
		allocCancel()
	}
	if pgid > 0 {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
	}
}

// Run executes one browser action list. Calls are serialized; the browser process is reused.
func (m *BrowserManager) Run(ctx context.Context, req sandbox.BrowserRequest) (sandbox.BrowserResult, error) {
	if err := req.Validate(); err != nil {
		return sandbox.BrowserResult{}, err
	}
	opCtx, cancel := context.WithTimeout(ctx, browserTimeout)
	defer cancel()
	select {
	case m.slot <- struct{}{}:
		defer func() { <-m.slot }()
	case <-opCtx.Done():
		return sandbox.BrowserResult{}, opCtx.Err()
	}

	if err := m.ensureStarted(opCtx); err != nil {
		return sandbox.BrowserResult{}, err
	}
	m.mu.Lock()
	browserCtx := m.browserCtx
	m.mu.Unlock()
	if browserCtx == nil {
		return sandbox.BrowserResult{}, errors.New("browser is not running")
	}

	// Keep one persistent target/page across tool calls. Creating a fresh
	// chromedp browser context per call discarded the page after a successful
	// navigate, so the next evaluate/screenshot saw about:blank.
	reqCtx, cancelTimeout := context.WithTimeout(browserCtx, browserTimeout)
	defer cancelTimeout()
	if _, err := chromedp.Run(reqCtx, chromedp.EmulateViewport(1280, 720)); err != nil {
		return sandbox.BrowserResult{}, fmt.Errorf("browser viewport: %w", err)
	}

	out := sandbox.BrowserResult{}
	prefix := "browser-" + randomHex(16)
	remaining := browserOutputLimit
	screenshotCount := 0

	for _, action := range req.Actions {
		actionCtx, cancelAction := context.WithTimeout(reqCtx, actionTimeout(action))
		output, shot, err := m.runAction(actionCtx, action)
		cancelAction()

		result := sandbox.BrowserActionResult{Type: action.Type, OK: err == nil}
		if err != nil {
			result.Error = err.Error()
			out.Results = append(out.Results, result)
			break
		}
		if len(output) > browserActionOutLimit {
			output = truncateUTF8(output, browserActionOutLimit)
			result.Truncated = true
		}
		if len(output) > remaining {
			output = truncateUTF8(output, remaining)
			result.Truncated = true
		}
		result.Output = output
		remaining -= len(output)
		out.Results = append(out.Results, result)

		if len(shot) == 0 {
			continue
		}
		screenshotCount++
		if screenshotCount > sandbox.MaxBrowserScreenshots {
			out.Results[len(out.Results)-1].OK = false
			out.Results[len(out.Results)-1].Error = "screenshot limit exceeded"
			break
		}
		name := fmt.Sprintf("%s-%d.png", prefix, screenshotCount)
		if err := m.writeScreenshot(name, shot); err != nil {
			out.Results[len(out.Results)-1].OK = false
			out.Results[len(out.Results)-1].Error = err.Error()
			break
		}
		out.ScreenshotPaths = append(out.ScreenshotPaths, name)
	}
	return out, nil
}

func actionTimeout(action sandbox.BrowserAction) time.Duration {
	if action.TimeoutMS > 0 {
		return time.Duration(action.TimeoutMS) * time.Millisecond
	}
	return browserActionTimeout
}

func (m *BrowserManager) ensureStarted(ctx context.Context) error {
	m.startMu.Lock()
	defer m.startMu.Unlock()

	m.mu.Lock()
	running := m.browserCtx != nil && m.cmd != nil && m.cmd.Process != nil
	m.mu.Unlock()
	if running {
		return nil
	}
	m.stopLocked()

	if err := m.checkNetworkReady(); err != nil {
		return err
	}
	if m.uid <= 0 || m.gid <= 0 || m.uid == os.Geteuid() {
		return errors.New("browser requires a separate non-root identity")
	}
	if info, err := os.Stat(m.bin); err != nil || info.IsDir() {
		return fmt.Errorf("browser binary %q is unavailable", m.bin)
	}
	if info, err := os.Stat(browserRuntimeDir); err != nil || !info.IsDir() {
		return fmt.Errorf("browser runtime directory %q is unavailable", browserRuntimeDir)
	}
	readyPath := browserReadyPrefix + randomHex(8) + ".addr"

	token := randomHex(32)
	args := []string{
		"serve",
		"--host", "127.0.0.1",
		"--port", "0",
		"--ready-file", readyPath,
		"--workers", "1",
		"--max-connections", strconv.Itoa(browserMaxConnections),
		"--quiet",
	}
	if info, err := os.Stat("/usr/share/fonts"); err == nil && info.IsDir() {
		args = append(args, "--font-dir", "/usr/share/fonts")
	}

	cmd := exec.Command(m.bin, args...)
	cmd.Env = []string{
		"HOME=" + browserRuntimeDir + "/tmp",
		"TMPDIR=" + browserRuntimeDir + "/tmp",
		"PATH=/usr/local/bin:/usr/bin:/bin",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
		"RUST_LOG=warn",
		"OBSCURA_CDP_TOKEN=" + token,
		"OBSCURA_NAV_TIMEOUT_MS=15000",
		"OBSCURA_FETCH_TIMEOUT_MS=15000",
		"OBSCURA_CDP_COMMAND_TIMEOUT_MS=20000",
		"OBSCURA_SCRIPT_DEADLINE_MS=15000",
	}
	if proxy := browserProxyURL(); proxy != "" {
		cmd.Env = append(cmd.Env, "OBSCURA_PROXY="+proxy)
	}
	cmd.Stdout = m.logs
	cmd.Stderr = m.logs
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid:    true,
		Credential: &syscall.Credential{Uid: uint32(m.uid), Gid: uint32(m.gid)},
		Pdeathsig:  syscall.SIGKILL,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start browser: %w", err)
	}
	pgid := cmd.Process.Pid
	m.mu.Lock()
	m.cmd = cmd
	m.pgid = pgid
	m.mu.Unlock()
	go m.waitBrowser(cmd)

	addr, err := waitBrowserReady(ctx, readyPath, cmd.Process)
	if err != nil {
		m.stopLocked()
		return fmt.Errorf("browser startup: %w (%s)", err, m.safeLogs())
	}
	_ = os.Remove(readyPath)
	wsURL, err := discoverBrowserWebSocket(ctx, addr, token)
	if err != nil {
		m.stopLocked()
		return fmt.Errorf("browser CDP discovery: %w", err)
	}
	allocCtx, allocCancel := remote.NewAllocator(context.Background(), wsURL,
		remote.WithDialHTTPHeader(http.Header{"Authorization": {"Bearer " + token}}))
	browserCtx, browserCancel := chromedp.NewContext(allocCtx)
	if _, err := chromedp.Run(browserCtx, chromedp.Func(func(context.Context, *chromedp.Target) error { return nil })); err != nil {
		browserCancel()
		allocCancel()
		m.stopLocked()
		return fmt.Errorf("browser CDP connect: %w", err)
	}
	watchCtx, watchCancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.allocCancel = allocCancel
	m.browserCancel = browserCancel
	m.browserCtx = browserCtx
	m.watchCancel = watchCancel
	m.mu.Unlock()
	go m.watchProcessGroup(watchCtx, pgid)
	return nil
}

func (m *BrowserManager) waitBrowser(cmd *exec.Cmd) {
	_ = cmd.Wait()
	m.mu.Lock()
	if m.cmd == cmd {
		m.cmd = nil
		m.pgid = 0
		if m.watchCancel != nil {
			m.watchCancel()
			m.watchCancel = nil
		}
		if m.browserCancel != nil {
			m.browserCancel()
			m.browserCancel = nil
		}
		if m.allocCancel != nil {
			m.allocCancel()
			m.allocCancel = nil
		}
		m.browserCtx = nil
	}
	m.mu.Unlock()
}

func (m *BrowserManager) checkNetworkReady() error {
	if m.networkReady == "" {
		return nil
	}
	info, err := os.Stat(m.networkReady)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o222 != 0 ||
		info.Sys().(*syscall.Stat_t).Uid != 0 {
		return errors.New("sandbox network policy is not ready")
	}
	return nil
}

func (m *BrowserManager) runAction(ctx context.Context, action sandbox.BrowserAction) (string, []byte, error) {
	switch action.Type {
	case "navigate":
		// Do not wait for Page.loadEventFired: heavy sites frequently keep a
		// third-party request open and never let chromedp's Navigate return.
		// Commit the navigation, then wait briefly for the document to leave
		// the initial loading state.
		if _, err := chromedp.Run(ctx, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
			result, err := cdp.Call(ctx, target, page.Navigate, page.NavigateParams{URL: action.URL})
			if err != nil {
				return err
			}
			if result.ErrorText != "" {
				return errors.New(result.ErrorText)
			}
			return nil
		})); err != nil {
			return "", nil, err
		}
		waitCtx, cancelWait := context.WithTimeout(ctx, 15*time.Second)
		defer cancelWait()
		current := ""
		for waitCtx.Err() == nil {
			if href, err := chromedp.Run(waitCtx, chromedp.Evaluate[string](`String(location.href)`)); err == nil {
				current = href
				if href != "" && href != "about:blank" {
					break
				}
			}
			select {
			case <-waitCtx.Done():
			case <-time.After(100 * time.Millisecond):
			}
		}
		if current == "" || current == "about:blank" {
			return "", nil, fmt.Errorf("navigation did not commit (still %q)", current)
		}
		readyCtx, cancelReady := context.WithTimeout(ctx, 8*time.Second)
		defer cancelReady()
		for readyCtx.Err() == nil {
			if ready, err := chromedp.Run(readyCtx, chromedp.Evaluate[bool](`document.readyState !== "loading"`)); err == nil && ready {
				break
			}
			select {
			case <-readyCtx.Done():
			case <-time.After(100 * time.Millisecond):
			}
		}
		return "", nil, nil
	case "wait":
		return "", nil, m.waitForSelector(ctx, action.Selector)
	case "click":
		return "", nil, evalBool(ctx, clickExpression(action.Selector))
	case "type":
		if err := evalBool(ctx, typeExpression(action.Selector, action.Text)); err != nil {
			return "", nil, err
		}
		if action.Submit {
			return "", nil, evalBool(ctx, submitExpression(action.Selector))
		}
		return "", nil, nil
	case "extract":
		return m.extract(ctx, action)
	case "evaluate":
		value, err := chromedp.Run(ctx, chromedp.Evaluate[any](action.Expression))
		if err != nil {
			return "", nil, err
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return "", nil, err
		}
		return string(raw), nil, nil
	case "screenshot":
		var (
			data []byte
			err  error
		)
		if action.FullPage {
			data, err = chromedp.Run(ctx, chromedp.FullScreenshot(100))
		} else {
			data, err = chromedp.Run(ctx, chromedp.CaptureScreenshot())
		}
		if err != nil {
			return "", nil, err
		}
		if len(data) > maxBrowserScreenshot {
			return "", nil, fmt.Errorf("screenshot exceeds %d bytes", maxBrowserScreenshot)
		}
		return "", data, nil
	case "reload":
		_, err := chromedp.Run(ctx, chromedp.Reload())
		return "", nil, err
	case "back":
		_, err := chromedp.Run(ctx, chromedp.NavigateBack())
		return "", nil, err
	case "forward":
		_, err := chromedp.Run(ctx, chromedp.NavigateForward())
		return "", nil, err
	default:
		return "", nil, fmt.Errorf("unsupported browser action %q", action.Type)
	}
}

func (m *BrowserManager) extract(ctx context.Context, action sandbox.BrowserAction) (string, []byte, error) {
	selector := action.Selector
	if selector == "" {
		selector = "body"
	}
	switch action.Format {
	case "html":
		out, err := chromedp.Run(ctx, chromedp.Evaluate[string](extractExpression(selector, "outerHTML")))
		return out, nil, err
	case "markdown":
		out, err := chromedp.Run(ctx, browserMarkdownAction())
		return out, nil, err
	default:
		out, err := chromedp.Run(ctx, chromedp.Evaluate[string](extractExpression(selector, "innerText")))
		return out, nil, err
	}
}

func (m *BrowserManager) waitForSelector(ctx context.Context, selector string) error {
	expression := fmt.Sprintf("!!document.querySelector(%s)", jsString(selector))
	for {
		found, err := chromedp.Run(ctx, chromedp.Evaluate[bool](expression))
		if err != nil {
			return err
		}
		if found {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func evalBool(ctx context.Context, expression string) error {
	_, err := chromedp.Run(ctx, chromedp.Evaluate[bool](expression))
	return err
}

func clickExpression(selector string) string {
	return fmt.Sprintf(`(() => {
		const el = document.querySelector(%s);
		if (!el) throw new Error('selector not found: ' + %s);
		el.click();
		return true;
	})()`, jsString(selector), jsString(selector))
}

func typeExpression(selector, text string) string {
	return fmt.Sprintf(`(() => {
		const el = document.querySelector(%s);
		if (!el) throw new Error('selector not found: ' + %s);
		el.focus();
		if (el.isContentEditable) {
			el.textContent = %s;
		} else {
			const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
			const setter = Object.getOwnPropertyDescriptor(proto, 'value')?.set;
			if (setter) setter.call(el, %s); else el.value = %s;
		}
		el.dispatchEvent(new Event('input', {bubbles: true}));
		el.dispatchEvent(new Event('change', {bubbles: true}));
		return true;
	})()`, jsString(selector), jsString(selector), jsString(text), jsString(text), jsString(text))
}

func submitExpression(selector string) string {
	return fmt.Sprintf(`(() => {
		const el = document.querySelector(%s);
		if (!el) throw new Error('selector not found: ' + %s);
		const form = el.form || el.closest('form');
		if (!form) throw new Error('element is not inside a form');
		if (typeof form.requestSubmit === 'function') form.requestSubmit(); else form.submit();
		return true;
	})()`, jsString(selector), jsString(selector))
}

func extractExpression(selector, property string) string {
	return fmt.Sprintf(`(() => {
		const el = document.querySelector(%s);
		if (!el) return '';
		return el.%s || '';
	})()`, jsString(selector), property)
}

func jsString(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func browserMarkdownAction() chromedp.Action[string] {
	return func(ctx context.Context, target *chromedp.Target) (string, error) {
		type params struct{}
		type result struct {
			Markdown string `json:"markdown"`
		}
		res, err := cdp.Call(ctx, target, cdp.Command[params, result]{Method: "LP.getMarkdown"}, params{})
		return res.Markdown, err
	}
}

func (m *BrowserManager) writeScreenshot(name string, data []byte) error {
	if strings.ContainsRune(name, os.PathSeparator) || strings.Contains(name, "..") {
		return errors.New("invalid screenshot name")
	}
	path := filepath.Join(m.cfg.WorkspaceRoot, name)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return fmt.Errorf("write browser screenshot: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return fmt.Errorf("write browser screenshot: %w", err)
	}
	return file.Close()
}

func (m *BrowserManager) watchProcessGroup(ctx context.Context, pgid int) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			entries, err := os.ReadDir("/proc")
			if err != nil {
				continue
			}
			for _, entry := range entries {
				pid, err := strconv.Atoi(entry.Name())
				if err != nil || pid == os.Getpid() {
					continue
				}
				comm, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "comm"))
				if err != nil || strings.TrimSpace(string(comm)) != "obscura" {
					continue
				}
				if processPGID, err := syscall.Getpgid(pid); err == nil {
					if processPGID == pgid {
						continue
					}
					_ = syscall.Kill(-processPGID, syscall.SIGKILL)
				} else {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}
	}
}

func waitBrowserReady(ctx context.Context, path string, process *os.Process) (string, error) {
	deadline := time.Now().Add(browserStartupTimeout)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(path); err == nil {
			if addr := strings.TrimSpace(string(data)); addr != "" {
				return addr, nil
			}
		}
		if process != nil {
			if err := process.Signal(syscall.Signal(0)); err != nil {
				return "", errors.New("browser exited before becoming ready")
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return "", errors.New("timed out waiting for browser address")
}

func discoverBrowserWebSocket(ctx context.Context, addr, token string) (string, error) {
	raw := strings.TrimSpace(addr)
	var ready struct {
		Host          string `json:"host"`
		Port          int    `json:"port"`
		WebSocketPath string `json:"websocket_path"`
	}
	if err := json.Unmarshal([]byte(raw), &ready); err == nil && ready.Host != "" && ready.Port > 0 {
		path := ready.WebSocketPath
		if path == "" {
			path = "/devtools/browser"
		}
		return "ws://" + net.JoinHostPort(ready.Host, strconv.Itoa(ready.Port)) + path, nil
	}
	if strings.HasPrefix(raw, "ws://") || strings.HasPrefix(raw, "wss://") {
		return raw, nil
	}
	if !strings.Contains(raw, "://") {
		raw = "ws://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "", fmt.Errorf("invalid CDP address %q", addr)
	}
	if parsed.Scheme == "http" {
		parsed.Scheme = "ws"
	} else if parsed.Scheme == "https" {
		parsed.Scheme = "wss"
	}
	if parsed.Path == "" || parsed.Path == "/" {
		versionURL := "http://" + parsed.Host + "/json/version"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, versionURL, nil)
		if err == nil {
			req.Header.Set("Authorization", "Bearer "+token)
			if resp, err := http.DefaultClient.Do(req); err == nil {
				var version struct {
					WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
				}
				_ = json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&version)
				_ = resp.Body.Close()
				if version.WebSocketDebuggerURL != "" {
					return version.WebSocketDebuggerURL, nil
				}
			}
		}
		parsed.Path = "/devtools/browser"
	}
	return parsed.String(), nil
}

func browserProxyURL() string {
	addr := strings.TrimSpace(os.Getenv("SANDBOX_EGRESS_SOCKS5_ADDR"))
	if addr == "" {
		return ""
	}
	port := strings.TrimSpace(os.Getenv("SANDBOX_EGRESS_SOCKS5_PORT"))
	if port == "" {
		port = "1080"
	}
	proxy := &url.URL{Scheme: "socks5h", Host: net.JoinHostPort(addr, port)}
	if username := os.Getenv("SANDBOX_EGRESS_SOCKS5_USERNAME"); username != "" {
		proxy.User = url.UserPassword(username, os.Getenv("SANDBOX_EGRESS_SOCKS5_PASSWORD"))
	}
	return proxy.String()
}

func truncateUTF8(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(value) <= limit {
		return value
	}
	return strings.ToValidUTF8(value[:limit], "")
}

type boundedBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (b *boundedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, data...)
	if len(b.buf) > b.max {
		b.buf = append([]byte(nil), b.buf[len(b.buf)-b.max:]...)
	}
	return len(data), nil
}

func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

func (m *BrowserManager) safeLogs() string {
	logs := m.logs.String()
	if proxy := browserProxyURL(); proxy != "" {
		logs = strings.ReplaceAll(logs, proxy, "socks5h://<redacted>")
	}
	return strings.TrimSpace(logs)
}

func (s *Server) WithBrowser(browser *BrowserManager) *Server {
	s.browser = browser
	return s
}

func (s *Server) handleBrowser(w http.ResponseWriter, r *http.Request) {
	if s.browser == nil || s.authToken == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "sandbox browser is not enabled"})
		return
	}
	var in sandbox.BrowserRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil || decoder.Decode(&struct{}{}) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid browser request"})
		return
	}
	if err := in.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	out, err := s.browser.Run(r.Context(), in)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, out)
}
