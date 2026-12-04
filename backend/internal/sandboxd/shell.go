package sandboxd

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

const (
	maxSessionsPerSandbox = 16
	defaultSyncTimeoutMS  = 30_000
	maxSyncTimeoutMS      = 120_000
	defaultPollWaitMS     = 5_000
	maxPollWaitMS         = 30_000
	defaultOutputMaxBytes = 64 * 1024
	sessionBufferCapBytes = 2 * 1024 * 1024 // 2 MB rolling in-memory buffer per shell session
	initialReadyTimeout   = 5 * time.Second
)

// ShellConfig configures the persistent PTY shell session manager.
type ShellConfig struct {
	WorkspaceRoot string
	TempDir       string
	ShellPath     string
	ShellUID      int // -1 preserves current UID (useful for unprivileged unit tests)
	ShellGID      int // -1 preserves current GID
}

// ShellManager owns all active reusable PTY shell sessions inside a sandbox.
type ShellManager struct {
	cfg      ShellConfig
	mu       sync.Mutex
	sessions map[string]*shellSession
}

// NewShellManager creates a ShellManager rooted at cfg.WorkspaceRoot.
func NewShellManager(cfg ShellConfig) (*ShellManager, error) {
	if strings.TrimSpace(cfg.WorkspaceRoot) == "" {
		return nil, fmt.Errorf("workspace root is required")
	}
	if strings.TrimSpace(cfg.TempDir) == "" {
		cfg.TempDir = filepath.Join(os.TempDir(), "yuki-sandboxd")
	}
	if strings.TrimSpace(cfg.ShellPath) == "" {
		cfg.ShellPath = "/bin/bash"
	}
	if err := os.MkdirAll(cfg.WorkspaceRoot, 0o755); err != nil {
		return nil, fmt.Errorf("create workspace root: %w", err)
	}
	if err := os.MkdirAll(cfg.TempDir, 0o755); err != nil {
		return nil, fmt.Errorf("create sandboxd temp dir: %w", err)
	}
	return &ShellManager{
		cfg:      cfg,
		sessions: make(map[string]*shellSession),
	}, nil
}

// CloseAll terminates every open shell session and process group cleanly.
func (m *ShellManager) CloseAll() {
	m.mu.Lock()
	list := make([]*shellSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.sessions = make(map[string]*shellSession)
	m.mu.Unlock()

	for _, s := range list {
		s.close()
	}
}

type shellSession struct {
	id       string
	cmd      *exec.Cmd
	ptmx     *os.File
	pgid     int
	tempDir  string
	shellUID int
	shellGID int

	mu             sync.Mutex
	notifyCh       chan struct{}
	state          string // "idle" | "running" | "closed"
	cwd            string
	currentExecID  string
	commandScript  string
	activeSentinel string
	lastExitCode   *int

	// Rolling output buffer with monotonic totalBytesWritten offset.
	buf        []byte
	baseOffset int64
	totalBytes int64
	pendingRaw string // small tail buffer to detect sentinels split across PTY read boundaries
}

func (s *shellSession) signalChangeLocked() {
	close(s.notifyCh)
	s.notifyCh = make(chan struct{})
}

func (s *shellSession) appendOutputLocked(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	s.buf = append(s.buf, chunk...)
	s.totalBytes += int64(len(chunk))
	if len(s.buf) > sessionBufferCapBytes {
		excess := len(s.buf) - sessionBufferCapBytes
		s.buf = append([]byte(nil), s.buf[excess:]...)
		s.baseOffset += int64(excess)
	}
}

func (s *shellSession) sliceSinceLocked(offset int64, maxBytes int) (out string, nextOffset int64, truncated bool) {
	if maxBytes <= 0 {
		maxBytes = defaultOutputMaxBytes
	}
	if offset < s.baseOffset {
		offset = s.baseOffset
		truncated = true
	}
	if offset >= s.totalBytes {
		return "", s.totalBytes, truncated
	}
	startIdx := int(offset - s.baseOffset)
	avail := s.buf[startIdx:]
	if len(avail) > maxBytes {
		avail = avail[:maxBytes]
		truncated = true
		nextOffset = offset + int64(len(avail))
	} else {
		nextOffset = s.totalBytes
	}
	return string(avail), nextOffset, truncated
}

// Open starts a persistent reusable bash PTY session with scrubbed environment variables.
func (m *ShellManager) Open(ctx context.Context, req OpenShellRequest) (OpenShellResponse, error) {
	m.mu.Lock()
	if len(m.sessions) >= maxSessionsPerSandbox {
		m.mu.Unlock()
		return OpenShellResponse{}, fmt.Errorf("maximum active shell sessions (%d) reached", maxSessionsPerSandbox)
	}
	m.mu.Unlock()

	cwd, err := ResolveSafePath(m.cfg.WorkspaceRoot, req.Cwd)
	if err != nil {
		return OpenShellResponse{}, err
	}
	if st, err := os.Stat(cwd); err != nil || !st.IsDir() {
		return OpenShellResponse{}, fmt.Errorf("working directory %q does not exist", req.Cwd)
	}

	cmd := exec.Command(m.cfg.ShellPath, "--noprofile", "--norc")
	cmd.Dir = cwd
	cmd.Env = buildCleanShellEnv(cwd, req.Env)

	sysAttr := &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
	}
	sysAttr.Credential = workspaceCredential(m.cfg)

	ptmx, err := pty.StartWithAttrs(cmd, &pty.Winsize{Rows: 40, Cols: 160}, sysAttr)
	if err != nil {
		return OpenShellResponse{}, fmt.Errorf("start pty shell: %w", err)
	}
	// Disable PTY echo & CR translation at kernel termios level BEFORE writing any bytes.
	disablePTYEcho(ptmx)

	pgid := cmd.Process.Pid
	if g, gerr := syscall.Getpgid(cmd.Process.Pid); gerr == nil && g > 0 {
		pgid = g
	}

	sessID := "sh_" + randomHex(8)
	sess := &shellSession{
		id:       sessID,
		cmd:      cmd,
		ptmx:     ptmx,
		pgid:     pgid,
		tempDir:  m.cfg.TempDir,
		shellUID: m.cfg.ShellUID,
		shellGID: m.cfg.ShellGID,
		notifyCh: make(chan struct{}),
		state:    "idle",
		cwd:      cwd,
	}

	go sess.readLoop()
	go sess.waitLoop()

	// Split sentinel across two printf args so even if a child ever re-enables echo,
	// the echoed command line can NEVER match the contiguous sentinel token.
	initPrefix := "__YUKI_INIT_"
	initSuffix := randomHex(12) + "__"
	initSentinel := initPrefix + initSuffix
	sess.mu.Lock()
	sess.state = "running"
	sess.activeSentinel = initSentinel
	sess.mu.Unlock()

	initCmd := fmt.Sprintf("export PS1='' PS2=''; printf '\\n%%s%%s:0:%%s\\n' %q %q \"$PWD\"\n", initPrefix, initSuffix)
	if _, err := ptmx.Write([]byte(initCmd)); err != nil {
		sess.close()
		return OpenShellResponse{}, fmt.Errorf("initialize shell pty: %w", err)
	}

	readyCtx, cancel := context.WithTimeout(ctx, initialReadyTimeout)
	defer cancel()
	if err := sess.waitIdle(readyCtx); err != nil {
		sess.close()
		return OpenShellResponse{}, fmt.Errorf("wait for shell initialization: %w", err)
	}

	// Reset output buffer after bootstrap so user commands start with a clean output cursor.
	sess.mu.Lock()
	sess.buf = nil
	sess.baseOffset = 0
	sess.totalBytes = 0
	sess.lastExitCode = nil
	sess.currentExecID = ""
	sess.mu.Unlock()

	m.mu.Lock()
	m.sessions[sessID] = sess
	m.mu.Unlock()

	return OpenShellResponse{
		SessionID: sessID,
		Cwd:       sess.getCwd(),
		State:     "idle",
	}, nil
}

// Exec runs a command inside an existing persistent shell session (sync with auto-async fallback, or pure async).
func (m *ShellManager) Exec(ctx context.Context, sessionID string, req ExecShellRequest) (ExecShellResponse, error) {
	if strings.TrimSpace(req.Command) == "" {
		return ExecShellResponse{}, fmt.Errorf("command is required")
	}
	sess, err := m.getSession(sessionID)
	if err != nil {
		return ExecShellResponse{}, err
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = "sync"
	}
	if mode != "sync" && mode != "async" {
		return ExecShellResponse{}, fmt.Errorf("invalid mode %q (expected sync or async)", req.Mode)
	}

	execID := "ex_" + randomHex(8)
	sentinelPrefix := "__YUKI_SENTINEL_"
	sentinelSuffix := randomHex(12) + "__"
	sentinel := sentinelPrefix + sentinelSuffix
	scriptPath := filepath.Join(sess.tempDir, fmt.Sprintf("cmd-%s.sh", execID))
	if err := os.WriteFile(scriptPath, []byte(req.Command+"\n"), 0o644); err != nil {
		return ExecShellResponse{}, fmt.Errorf("write command script: %w", err)
	}

	sess.mu.Lock()
	if sess.state == "closed" {
		sess.mu.Unlock()
		_ = os.Remove(scriptPath)
		return ExecShellResponse{}, fmt.Errorf("shell session %s is closed", sessionID)
	}
	if sess.state == "running" {
		sess.mu.Unlock()
		_ = os.Remove(scriptPath)
		return ExecShellResponse{}, fmt.Errorf("shell session %s is busy running %s; open another session or poll/signal first", sessionID, sess.currentExecID)
	}
	startOffset := sess.totalBytes
	sess.state = "running"
	sess.currentExecID = execID
	sess.commandScript = scriptPath
	sess.activeSentinel = sentinel
	sess.lastExitCode = nil
	sess.signalChangeLocked()
	sess.mu.Unlock()

	// Execute via `source` so cd/export/venv/aliases persist in the live bash process with zero quoting/heredoc issues.
	// Split sentinel across two printf args so command echo can never spoof completion.
	wrapper := fmt.Sprintf("source %q; __yuki_ec=$?; printf '\\n%%s%%s:%%d:%%s\\n' %q %q \"$__yuki_ec\" \"$PWD\"\n",
		scriptPath, sentinelPrefix, sentinelSuffix)
	if _, err := sess.ptmx.Write([]byte(wrapper)); err != nil {
		sess.mu.Lock()
		sess.removeCommandScriptLocked()
		sess.state = "idle"
		sess.activeSentinel = ""
		sess.signalChangeLocked()
		sess.mu.Unlock()
		return ExecShellResponse{}, fmt.Errorf("write command to pty: %w", err)
	}

	if mode == "async" {
		return ExecShellResponse{
			SessionID:  sessionID,
			ExecID:     execID,
			Status:     "running",
			Cwd:        sess.getCwd(),
			Output:     "",
			NextOffset: startOffset,
		}, nil
	}

	// Sync mode: wait up to timeoutMS, and if still running, downgrade cleanly to async without killing!
	timeoutMS := req.TimeoutMS
	if timeoutMS <= 0 {
		timeoutMS = defaultSyncTimeoutMS
	}
	if timeoutMS > maxSyncTimeoutMS {
		timeoutMS = maxSyncTimeoutMS
	}

	waitCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutMS)*time.Millisecond)
	defer cancel()
	_ = sess.waitIdle(waitCtx)

	sess.mu.Lock()
	defer sess.mu.Unlock()
	out, nextOff, trunc := sess.sliceSinceLocked(startOffset, defaultOutputMaxBytes)
	status := "running"
	var exitCode *int
	if sess.state == "idle" {
		status = "completed"
		if sess.lastExitCode != nil {
			ec := *sess.lastExitCode
			exitCode = &ec
		}
	} else if sess.state == "closed" {
		status = "completed"
		ec := -1
		if sess.lastExitCode != nil {
			ec = *sess.lastExitCode
		}
		exitCode = &ec
	}
	return ExecShellResponse{
		SessionID:  sessionID,
		ExecID:     execID,
		Status:     status,
		ExitCode:   exitCode,
		Cwd:        sess.cwd,
		Output:     out,
		NextOffset: nextOff,
		Truncated:  trunc,
	}, nil
}

// Poll performs long-polling for new output bytes or command completion on a shell session.
func (m *ShellManager) Poll(ctx context.Context, sessionID string, req PollShellRequest) (PollShellResponse, error) {
	sess, err := m.getSession(sessionID)
	if err != nil {
		return PollShellResponse{}, err
	}

	waitMS := req.WaitMS
	if waitMS < 0 {
		waitMS = 0
	}
	if waitMS == 0 {
		waitMS = defaultPollWaitMS
	}
	if waitMS > maxPollWaitMS {
		waitMS = maxPollWaitMS
	}

	deadline := time.Now().Add(time.Duration(waitMS) * time.Millisecond)

	for {
		sess.mu.Lock()
		hasNew := sess.totalBytes > req.Offset
		done := sess.state == "idle" || sess.state == "closed"
		ch := sess.notifyCh
		if hasNew || done || time.Now().After(deadline) {
			out, nextOff, _ := sess.sliceSinceLocked(req.Offset, req.MaxBytes)
			status := sess.state
			if status == "idle" && sess.currentExecID != "" {
				status = "completed"
			}
			var ec *int
			if sess.lastExitCode != nil {
				v := *sess.lastExitCode
				ec = &v
			}
			resp := PollShellResponse{
				SessionID:  sessionID,
				ExecID:     sess.currentExecID,
				Status:     status,
				ExitCode:   ec,
				Cwd:        sess.cwd,
				Output:     out,
				NextOffset: nextOff,
				EOF:        (sess.state == "idle" || sess.state == "closed") && nextOff >= sess.totalBytes,
			}
			sess.mu.Unlock()
			return resp, nil
		}
		sess.mu.Unlock()

		timer := time.NewTimer(time.Until(deadline))
		select {
		case <-ctx.Done():
			timer.Stop()
			return PollShellResponse{}, ctx.Err()
		case <-ch:
			timer.Stop()
		case <-timer.C:
		}
	}
}

// Interact writes interactive stdin to the PTY, sends a POSIX signal to the entire process group, or closes the session.
func (m *ShellManager) Interact(_ context.Context, sessionID string, req InteractShellRequest) error {
	sess, err := m.getSession(sessionID)
	if err != nil {
		return err
	}

	if req.Input != "" {
		if _, err := sess.ptmx.Write([]byte(req.Input)); err != nil {
			return fmt.Errorf("write stdin to pty: %w", err)
		}
	}

	if sigName := strings.ToUpper(strings.TrimSpace(req.Signal)); sigName != "" {
		var sig syscall.Signal
		switch sigName {
		case "SIGINT", "INT":
			sig = syscall.SIGINT
		case "SIGTERM", "TERM":
			sig = syscall.SIGTERM
		case "SIGKILL", "KILL":
			sig = syscall.SIGKILL
		default:
			return fmt.Errorf("unsupported signal %q", req.Signal)
		}
		// Signal the entire process group (-pgid) so child subtrees are cleaned up without orphans.
		if err := syscall.Kill(-sess.pgid, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
			return fmt.Errorf("signal process group -%d (%s): %w", sess.pgid, sigName, err)
		}
		if sig == syscall.SIGKILL {
			req.Close = true
		}
	}

	if req.Close {
		m.mu.Lock()
		delete(m.sessions, sessionID)
		m.mu.Unlock()
		sess.close()
	}
	return nil
}

func (m *ShellManager) getSession(sessionID string) (*shellSession, error) {
	m.mu.Lock()
	sess, ok := m.sessions[sessionID]
	m.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("shell session %q not found", sessionID)
	}
	return sess, nil
}

func (s *shellSession) getCwd() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cwd
}

func (s *shellSession) waitIdle(ctx context.Context) error {
	for {
		s.mu.Lock()
		if s.state == "idle" || s.state == "closed" {
			s.mu.Unlock()
			return nil
		}
		ch := s.notifyCh
		s.mu.Unlock()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}

func (s *shellSession) readLoop() {
	tmp := make([]byte, 8192)
	for {
		n, err := s.ptmx.Read(tmp)
		if n > 0 {
			s.consumePTYChunk(tmp[:n])
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				// Expected on PTY close (EIO on Linux when slave closes).
			}
			s.mu.Lock()
			if s.pendingRaw != "" {
				s.appendOutputLocked([]byte(s.pendingRaw))
				s.pendingRaw = ""
			}
			s.state = "closed"
			s.activeSentinel = ""
			s.signalChangeLocked()
			s.mu.Unlock()
			return
		}
	}
}

func (s *shellSession) consumePTYChunk(raw []byte) {
	// Normalize CRLF emitted by Linux PTY so sentinel parsing is deterministic.
	cleaned := bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.activeSentinel == "" {
		s.appendOutputLocked(cleaned)
		s.signalChangeLocked()
		return
	}

	combined := s.pendingRaw + string(cleaned)
	s.pendingRaw = ""

	idx := strings.Index(combined, s.activeSentinel+":")
	if idx >= 0 {
		// Wait until we have the trailing newline after sentinel:exitcode:cwd.
		rest := combined[idx:]
		nl := strings.IndexByte(rest, '\n')
		if nl < 0 {
			// Emit text strictly preceding the sentinel and hold the partial sentinel line.
			if idx > 0 {
				s.appendOutputLocked([]byte(strings.TrimSuffix(combined[:idx], "\n")))
			}
			s.pendingRaw = rest
			s.signalChangeLocked()
			return
		}

		// Split visible output before sentinel, parse sentinel line, and keep any trailing bytes.
		before := combined[:idx]
		// Remove the leading newline injected right before the sentinel by our printf.
		before = strings.TrimSuffix(before, "\n")
		if before != "" {
			s.appendOutputLocked([]byte(before))
		}

		sentinelLine := rest[:nl]
		after := rest[nl+1:]
		if ec, newCwd, ok := parseSentinelLine(s.activeSentinel, sentinelLine); ok {
			s.lastExitCode = &ec
			if newCwd != "" {
				s.cwd = newCwd
			}
		}
		s.activeSentinel = ""
		s.removeCommandScriptLocked()
		s.state = "idle"
		if after != "" {
			s.appendOutputLocked([]byte(after))
		}
		s.signalChangeLocked()
		return
	}

	// Keep a tiny lookbehind window (len(sentinel)+4) in pendingRaw in case sentinel spans reads.
	keep := len(s.activeSentinel) + 4
	if len(combined) > keep {
		emitLen := len(combined) - keep
		s.appendOutputLocked([]byte(combined[:emitLen]))
		s.pendingRaw = combined[emitLen:]
	} else {
		s.pendingRaw = combined
	}
	s.signalChangeLocked()
}

func (s *shellSession) waitLoop() {
	if s.cmd != nil {
		_ = s.cmd.Wait()
	}
	s.mu.Lock()
	s.state = "closed"
	s.activeSentinel = ""
	s.removeCommandScriptLocked()
	s.signalChangeLocked()
	s.mu.Unlock()
}

func (s *shellSession) removeCommandScriptLocked() {
	if s.commandScript != "" {
		_ = os.Remove(s.commandScript)
		s.commandScript = ""
	}
}

func (s *shellSession) close() {
	if s.pgid > 0 {
		_ = syscall.Kill(-s.pgid, syscall.SIGKILL)
	}
	if s.ptmx != nil {
		_ = s.ptmx.Close()
	}
}

func parseSentinelLine(sentinel, line string) (exitCode int, cwd string, ok bool) {
	prefix := sentinel + ":"
	if !strings.HasPrefix(line, prefix) {
		return 0, "", false
	}
	rest := strings.TrimPrefix(line, prefix)
	colon := strings.IndexByte(rest, ':')
	if colon < 0 {
		return 0, "", false
	}
	ec, err := strconv.Atoi(strings.TrimSpace(rest[:colon]))
	if err != nil {
		return 0, "", false
	}
	return ec, strings.TrimSpace(rest[colon+1:]), true
}

// Request the workspace identity even if the daemon lacks the capabilities to switch.
// If credentials cannot be applied, exec fails before the child can run as the daemon user.
func workspaceCredential(cfg ShellConfig) *syscall.Credential {
	if cfg.ShellUID < 0 || cfg.ShellGID < 0 || (os.Geteuid() == cfg.ShellUID && os.Getegid() == cfg.ShellGID) {
		return nil
	}
	return &syscall.Credential{Uid: uint32(cfg.ShellUID), Gid: uint32(cfg.ShellGID)}
}

// buildCleanShellEnv strips SANDBOX_AUTH_TOKEN and internal secrets before spawning user shells.
func buildCleanShellEnv(cwd string, extra map[string]string) []string {
	allowedBase := []string{
		"PATH=/home/workspace/.local/bin:/usr/local/bin:/usr/bin:/bin",
		"HOME=" + cwd,
		"TERM=xterm-256color",
		"LANG=C.UTF-8",
		"LC_ALL=C.UTF-8",
	}
	if hostPath := os.Getenv("PATH"); hostPath != "" {
		allowedBase[0] = "PATH=" + hostPath
	}
	for k, v := range extra {
		upper := strings.ToUpper(strings.TrimSpace(k))
		if upper == "" || upper == "SANDBOX_AUTH_TOKEN" || strings.HasPrefix(upper, "YUKI_INTERNAL_") {
			continue
		}
		allowedBase = append(allowedBase, fmt.Sprintf("%s=%s", k, v))
	}
	return allowedBase
}

func disablePTYEcho(ptmx *os.File) {
	t, err := unix.IoctlGetTermios(int(ptmx.Fd()), unix.TCGETS)
	if err != nil {
		return
	}
	t.Lflag &^= unix.ECHO | unix.ECHONL
	t.Oflag &^= unix.ONLCR
	_ = unix.IoctlSetTermios(int(ptmx.Fd()), unix.TCSETS, t)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
