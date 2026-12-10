package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"path"
	"path/filepath"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
)

const maxSandboxExportBytes = 50 << 20 // 50 MiB

type shellSession struct {
	cwd string
	env map[string]string
}

func (s *Service) runningToken(ctx context.Context, userID, assistantID uuid.UUID) (Sandbox, string, error) {
	inst, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return Sandbox{}, "", err
	}
	if inst.Status != StatusRunning || inst.ExternalID == "" {
		return Sandbox{}, "", domain.ValidationError("desktop is not running")
	}
	token, err := s.decryptRequired(inst.EnvdTokenEnc)
	if err != nil {
		return Sandbox{}, "", err
	}
	return inst, token, nil
}

// OpenShell returns a lightweight session handle. Commands are executed as
// bounded one-shot envd processes; cwd/env are carried by the handle.
func (s *Service) OpenShell(ctx context.Context, userID, assistantID uuid.UUID, cwd string, env map[string]string) (sandbox.ShellOpenResult, error) {
	if _, _, err := s.runningToken(ctx, userID, assistantID); err != nil {
		return sandbox.ShellOpenResult{}, err
	}
	sessionID := id.New().String()
	if cwd == "" {
		cwd = "/home/user"
	}
	s.sessions.Store(sessionID, shellSession{cwd: cwd, env: cloneEnv(env)})
	return sandbox.ShellOpenResult{SessionID: sessionID, Cwd: cwd, State: "running"}, nil
}

func (s *Service) ExecShell(ctx context.Context, userID, assistantID uuid.UUID, in sandbox.ShellExecInput) (sandbox.ShellExecResult, error) {
	if strings.TrimSpace(in.Command) == "" {
		return sandbox.ShellExecResult{}, domain.ValidationError("command is required")
	}
	inst, token, err := s.runningToken(ctx, userID, assistantID)
	if err != nil {
		return sandbox.ShellExecResult{}, err
	}
	sessionID := strings.TrimSpace(in.SessionID)
	session := shellSession{cwd: "/home/user"}
	if sessionID == "" {
		opened, err := s.OpenShell(ctx, userID, assistantID, "", nil)
		if err != nil {
			return sandbox.ShellExecResult{}, err
		}
		sessionID = opened.SessionID
	} else if raw, ok := s.sessions.Load(sessionID); ok {
		session = raw.(shellSession)
	}
	res, err := s.provider.Run(ctx, inst.ExternalID, token, in.Command, session.cwd, session.env)
	combine := func(a, b string) string {
		if a == "" {
			return b
		}
		if b == "" {
			return a
		}
		return a + b
	}
	output := combine(res.Stdout, res.Stderr)
	if err != nil {
		if trimmed := strings.TrimSpace(output); trimmed != "" {
			return sandbox.ShellExecResult{}, fmt.Errorf("%w: %s", err, trimmed)
		}
		return sandbox.ShellExecResult{}, err
	}
	if output == "" && res.ExitCode != 0 && res.Status != "" {
		output = res.Status
	}
	code := res.ExitCode
	return sandbox.ShellExecResult{
		SessionID: sessionID, Status: "completed", ExitCode: &code,
		Cwd: session.cwd, Output: output,
	}, nil
}

func (s *Service) PollShell(_ context.Context, _, _ uuid.UUID, sessionID string, offset int64, _ int) (sandbox.ShellPollResult, error) {
	return sandbox.ShellPollResult{SessionID: sessionID, Status: "completed", NextOffset: offset, EOF: true}, nil
}

func (s *Service) InteractShell(_ context.Context, _, _ uuid.UUID, _ string, _, _ string, _ bool) error {
	return nil
}

func (s *Service) ReadFile(ctx context.Context, userID, assistantID uuid.UUID, filePath string, startLine, endLine int) (sandbox.FileReadResult, error) {
	inst, token, err := s.runningToken(ctx, userID, assistantID)
	if err != nil {
		return sandbox.FileReadResult{}, err
	}
	reader, err := s.provider.OpenFile(ctx, inst.ExternalID, token, filePath)
	if err != nil {
		return sandbox.FileReadResult{}, err
	}
	raw := make([]byte, 0, 64*1024)
	buf := make([]byte, 32*1024)
	for {
		n, readErr := reader.Read(buf)
		if n > 0 {
			raw = append(raw, buf[:n]...)
			if len(raw) > 4<<20 {
				_ = reader.Close()
				return sandbox.FileReadResult{}, domain.ValidationError("file exceeds 4 MiB read limit")
			}
		}
		if readErr != nil {
			break
		}
	}
	_ = reader.Close()
	content := string(raw)
	lines := strings.Split(content, "\n")
	total := len(lines)
	if total > 0 && lines[total-1] == "" {
		total--
	}
	if startLine <= 0 {
		startLine = 1
	}
	if endLine <= 0 || endLine > total {
		endLine = total
	}
	if startLine > total {
		startLine = total
	}
	start := startLine - 1
	end := endLine
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	out := ""
	if start < len(lines) {
		out = strings.Join(lines[start:end], "\n")
	}
	return sandbox.FileReadResult{
		Path: filePath, Content: out, StartLine: startLine, EndLine: endLine,
		TotalLines: total, SizeBytes: int64(len(raw)), SHA256: crypto.SHA256Hex(raw),
	}, nil
}

func (s *Service) ListFiles(ctx context.Context, userID, assistantID uuid.UUID, root, glob string) (sandbox.FileListResult, error) {
	inst, token, err := s.runningToken(ctx, userID, assistantID)
	if err != nil {
		return sandbox.FileListResult{}, err
	}
	if strings.TrimSpace(root) == "" {
		root = "/home/user"
	}
	res, err := s.provider.Run(ctx, inst.ExternalID, token,
		`find "$YUKI_FIND_ROOT" -maxdepth 2 -printf '%y\t%s\t%p\n' 2>/dev/null || true`,
		"/home/user", map[string]string{"YUKI_FIND_ROOT": root})
	if err != nil {
		return sandbox.FileListResult{}, err
	}
	out := sandbox.FileListResult{Entries: []sandbox.FileEntry{}}
	for _, line := range strings.Split(strings.TrimSpace(res.Stdout), "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 {
			continue
		}
		var size int64
		_, _ = fmt.Sscanf(parts[1], "%d", &size)
		entryPath := parts[2]
		if glob != "" {
			ok, _ := path.Match(glob, path.Base(entryPath))
			if !ok {
				continue
			}
		}
		out.Entries = append(out.Entries, sandbox.FileEntry{Path: entryPath, IsDir: parts[0] == "d", SizeBytes: size})
		if len(out.Entries) >= 200 {
			out.Truncated = true
			break
		}
	}
	return out, nil
}

func (s *Service) WriteFile(ctx context.Context, userID, assistantID uuid.UUID, filePath, content string) (sandbox.FileWriteResult, error) {
	inst, token, err := s.runningToken(ctx, userID, assistantID)
	if err != nil {
		return sandbox.FileWriteResult{}, err
	}
	raw := []byte(content)
	if err := s.provider.WriteFile(ctx, inst.ExternalID, token, filePath, strings.NewReader(content)); err != nil {
		return sandbox.FileWriteResult{}, err
	}
	return sandbox.FileWriteResult{Path: filePath, SizeBytes: int64(len(raw)), SHA256: crypto.SHA256Hex(raw)}, nil
}

func (s *Service) EditFile(ctx context.Context, userID, assistantID uuid.UUID, filePath string, edits []sandbox.TextEdit, expectedSHA256 string) (sandbox.FileEditResult, error) {
	inst, token, err := s.runningToken(ctx, userID, assistantID)
	if err != nil {
		return sandbox.FileEditResult{}, err
	}
	reader, err := s.provider.OpenFile(ctx, inst.ExternalID, token, filePath)
	if err != nil {
		return sandbox.FileEditResult{}, err
	}
	raw := make([]byte, 0, 64*1024)
	buf := make([]byte, 32*1024)
	for {
		n, readErr := reader.Read(buf)
		if n > 0 {
			raw = append(raw, buf[:n]...)
		}
		if readErr != nil {
			break
		}
	}
	_ = reader.Close()
	if expectedSHA256 != "" && crypto.SHA256Hex(raw) != expectedSHA256 {
		return sandbox.FileEditResult{}, domain.ValidationError("file SHA-256 does not match expected value")
	}
	content := string(raw)
	for _, edit := range edits {
		if strings.Count(content, edit.OldText) != 1 {
			return sandbox.FileEditResult{}, domain.ValidationError("each edit old_text must occur exactly once")
		}
		content = strings.Replace(content, edit.OldText, edit.NewText, 1)
	}
	if err := s.provider.WriteFile(ctx, inst.ExternalID, token, filePath, strings.NewReader(content)); err != nil {
		return sandbox.FileEditResult{}, err
	}
	return sandbox.FileEditResult{Path: filePath, SizeBytes: int64(len(content)), SHA256: crypto.SHA256Hex([]byte(content)), EditsApplied: len(edits)}, nil
}

func (s *Service) ImportAssetToSandbox(ctx context.Context, userID, assistantID, assetID uuid.UUID, targetPath string) (sandbox.FileImportResult, error) {
	if s.media == nil {
		return sandbox.FileImportResult{}, domain.ValidationError("media service is not configured")
	}
	inst, token, err := s.runningToken(ctx, userID, assistantID)
	if err != nil {
		return sandbox.FileImportResult{}, err
	}
	link, expectedSHA, filename, size, err := s.media.PrepareSandboxImport(ctx, userID, assetID)
	if err != nil {
		return sandbox.FileImportResult{}, err
	}
	if strings.TrimSpace(targetPath) == "" {
		targetPath = filepath.Join("/home/user", filename)
	}
	res, err := s.provider.Run(ctx, inst.ExternalID, token,
		`curl -fsSL --create-dirs --output "$YUKI_TARGET" "$YUKI_URL" && stat -c %s "$YUKI_TARGET" && sha256sum "$YUKI_TARGET"`,
		"/home/user", map[string]string{"YUKI_URL": link, "YUKI_TARGET": targetPath})
	if err != nil {
		return sandbox.FileImportResult{}, err
	}
	if res.ExitCode != 0 {
		return sandbox.FileImportResult{}, fmt.Errorf("import asset exit %d: %s", res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	lines := strings.Split(strings.TrimSpace(res.Stdout), "\n")
	if len(lines) < 2 {
		return sandbox.FileImportResult{}, fmt.Errorf("unexpected import output: %s", res.Stdout)
	}
	var gotSize int64
	_, _ = fmt.Sscanf(lines[len(lines)-2], "%d", &gotSize)
	gotSHA := strings.Fields(lines[len(lines)-1])[0]
	if size > 0 && gotSize != size {
		return sandbox.FileImportResult{}, fmt.Errorf("imported size %d != expected %d", gotSize, size)
	}
	if expectedSHA != "" && gotSHA != expectedSHA {
		return sandbox.FileImportResult{}, fmt.Errorf("imported sha256 mismatch")
	}
	return sandbox.FileImportResult{AssetID: assetID, Path: targetPath, SizeBytes: gotSize, SHA256: gotSHA}, nil
}

func (s *Service) ExportFileFromSandbox(ctx context.Context, userID, assistantID uuid.UUID, sourcePath, filename string) (sandbox.FileExportResult, error) {
	if s.media == nil {
		return sandbox.FileExportResult{}, domain.ValidationError("media service is not configured")
	}
	inst, token, err := s.runningToken(ctx, userID, assistantID)
	if err != nil {
		return sandbox.FileExportResult{}, err
	}
	if strings.TrimSpace(filename) == "" {
		filename = filepath.Base(sourcePath)
	}
	contentType := mime.TypeByExtension(strings.ToLower(filepath.Ext(filename)))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	reader, err := s.provider.OpenFile(ctx, inst.ExternalID, token, sourcePath)
	if err != nil {
		return sandbox.FileExportResult{}, err
	}
	defer reader.Close()
	raw, err := io.ReadAll(io.LimitReader(reader, maxSandboxExportBytes+1))
	if err != nil {
		return sandbox.FileExportResult{}, fmt.Errorf("read sandbox artifact: %w", err)
	}
	if len(raw) == 0 {
		return sandbox.FileExportResult{}, domain.ValidationError("exported file is empty")
	}
	if len(raw) > maxSandboxExportBytes {
		return sandbox.FileExportResult{}, domain.ValidationError("exported file exceeds %d bytes limit", maxSandboxExportBytes)
	}
	completed, err := s.media.StoreSandboxExport(ctx, userID, filename, contentType, raw)
	if err != nil {
		return sandbox.FileExportResult{}, err
	}
	return sandbox.FileExportResult{
		AssetID: completed.ID, Filename: completed.Filename, SourcePath: sourcePath,
		SizeBytes: completed.SizeBytes, SHA256: crypto.SHA256Hex(raw), ContentType: completed.MimeType,
	}, nil
}

// RunBrowser executes CDP actions through the in-image helper, keeping 9222
// bound to loopback and never exposing it through the public sandbox URL.
func (s *Service) RunBrowser(ctx context.Context, userID, assistantID uuid.UUID, in sandbox.BrowserRequest) (sandbox.BrowserResult, error) {
	if err := in.Validate(); err != nil {
		return sandbox.BrowserResult{}, err
	}
	inst, token, err := s.runningToken(ctx, userID, assistantID)
	if err != nil {
		return sandbox.BrowserResult{}, err
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return sandbox.BrowserResult{}, err
	}
	// Store the per-call request under /home/user/.cache/yuki rather than sticky
	// /tmp to avoid Linux fs.protected_regular=2 EACCES when envd (running as root)
	// overwrites a user-owned file in /tmp, and to isolate concurrent calls.
	requestPath := fmt.Sprintf("/home/user/.cache/yuki/cdp-request-%s.json", id.New().String())
	if err := s.provider.WriteFile(ctx, inst.ExternalID, token, requestPath, strings.NewReader(string(payload))); err != nil {
		return sandbox.BrowserResult{}, err
	}
	cmd := buildCDPRunCommand(requestPath)
	res, err := s.provider.Run(ctx, inst.ExternalID, token, cmd, "/home/user", nil)
	if err != nil {
		if msg := strings.TrimSpace(res.Stderr); msg != "" {
			return sandbox.BrowserResult{}, fmt.Errorf("cdp helper: %w: %s", err, msg)
		}
		return sandbox.BrowserResult{}, err
	}
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(res.Stderr)
		if msg == "" {
			msg = strings.TrimSpace(res.Stdout)
		}
		return sandbox.BrowserResult{}, fmt.Errorf("cdp helper exit %d: %s", res.ExitCode, msg)
	}
	var out struct {
		Results []sandbox.BrowserActionResult `json:"results"`
		Paths   []string                      `json:"screenshot_paths"`
	}
	if err := json.Unmarshal([]byte(res.Stdout), &out); err != nil {
		return sandbox.BrowserResult{}, fmt.Errorf("decode cdp result: %w", err)
	}
	result := sandbox.BrowserResult{Results: out.Results}
	if s.media != nil {
		for _, screenshotPath := range out.Paths {
			file, err := s.ExportFileFromSandbox(ctx, userID, assistantID, screenshotPath, filepath.Base(screenshotPath))
			if err != nil {
				return sandbox.BrowserResult{}, fmt.Errorf("export browser screenshot: %w", err)
			}
			result.Screenshots = append(result.Screenshots, file)
		}
	} else {
		result.ScreenshotPaths = out.Paths
	}
	return result, nil
}

func buildCDPRunCommand(requestPath string) string {
	return fmt.Sprintf(`CDP_PORT=9222
if ! curl -fsS --max-time 1 "http://127.0.0.1:${CDP_PORT}/json/version" >/dev/null 2>&1; then
  export DISPLAY="${DISPLAY:-:0}"
  CHROME_PROFILE="$HOME/.config/google-chrome-yuki"
  mkdir -p "$CHROME_PROFILE"
  if [ -z "${DBUS_SESSION_BUS_ADDRESS:-}" ]; then
    XFCE_PID="$(pgrep -u "$(id -u)" -f '[x]fce4-session' | head -n 1 || true)"
    if [ -n "$XFCE_PID" ] && [ -r "/proc/$XFCE_PID/environ" ]; then
      DBUS_SESSION_BUS_ADDRESS="$(tr '\0' '\n' < "/proc/$XFCE_PID/environ" | sed -n 's/^DBUS_SESSION_BUS_ADDRESS=//p')"
      export DBUS_SESSION_BUS_ADDRESS
    fi
  fi
  if ! pgrep -u "$(id -u)" -f "remote-debugging-port=${CDP_PORT}" >/dev/null 2>&1; then
    nohup google-chrome-stable \
      --password-store=basic \
      --user-data-dir="$CHROME_PROFILE" \
      --remote-debugging-port="${CDP_PORT}" \
      --remote-debugging-address=127.0.0.1 \
      --no-first-run \
      --no-default-browser-check \
      --disable-dev-shm-usage \
      --disable-quic \
      --force-webrtc-ip-handling-policy=disable_non_proxied_udp \
      </dev/null >/tmp/chrome.log 2>&1 &
  fi
  for _ in $(seq 1 50); do
    curl -fsS --max-time 1 "http://127.0.0.1:${CDP_PORT}/json/version" >/dev/null 2>&1 && break
    sleep 0.2
  done
fi
python3 /opt/yuki/cdp.py %q
rc=$?
rm -f %q
exit $rc`, requestPath, requestPath)
}

func cloneEnv(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
