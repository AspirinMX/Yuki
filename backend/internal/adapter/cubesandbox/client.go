package cubesandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
	"github.com/AspirinMX/yuki/internal/sandboxd"
)

// Config configures the CubeSandbox control-plane (CubeAPI) & data-plane (CubeProxy -> yuki-sandboxd) adapter.
type Config struct {
	APIURL     string // CubeAPI / CubeMaster REST base URL (e.g. http://cubesandbox-api:3000)
	ProxyURL   string // CubeProxy L7 routing base URL (e.g. http://cubesandbox-proxy:8088)
	APIKey     string
	DaemonPort int // Port inside guest microVM where yuki-sandboxd listens (default 49990)
	Timeout    time.Duration
}

// Client implements BOTH sandbox.Provider (CubeSandbox microVM lifecycle) and
// sandbox.GuestClient (yuki-sandboxd HTTP API routed through CubeProxy).
type Client struct {
	apiURL     string
	proxyURL   string
	apiKey     string
	daemonPort int
	httpClient *http.Client
}

// NewClient constructs a CubeSandbox adapter.
func NewClient(cfg Config) *Client {
	port := cfg.DaemonPort
	if port <= 0 {
		port = 49990
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	return &Client{
		apiURL:     strings.TrimRight(strings.TrimSpace(cfg.APIURL), "/"),
		proxyURL:   strings.TrimRight(strings.TrimSpace(cfg.ProxyURL), "/"),
		apiKey:     strings.TrimSpace(cfg.APIKey),
		daemonPort: port,
		httpClient: &http.Client{Timeout: timeout},
	}
}

// ===== Control Plane: CubeSandbox E2B-compatible REST API =====

func (c *Client) CreateSandbox(ctx context.Context, req sandbox.CreateVMRequest) (string, error) {
	body := map[string]any{
		"templateID": req.TemplateID,
		"timeout":    req.IdleTimeoutSec,
		"metadata":   req.Metadata,
		"envVars":    req.EnvVars,
		"lifecycle":  map[string]any{"onTimeout": "pause", "autoResume": false},
	}
	var resp struct {
		SandboxID string `json:"sandboxID"`
		ID        string `json:"id"`
	}
	if err := c.doControlJSON(ctx, http.MethodPost, "/sandboxes", body, &resp); err != nil {
		return "", err
	}
	extID := resp.SandboxID
	if extID == "" {
		extID = resp.ID
	}
	if extID == "" {
		return "", fmt.Errorf("cubesandbox create returned empty sandbox id")
	}
	return extID, nil
}

func (c *Client) SandboxState(ctx context.Context, externalSandboxID string) (string, error) {
	var resp struct {
		State string `json:"state"`
	}
	if err := c.doControlJSON(ctx, http.MethodGet, "/sandboxes/"+externalSandboxID, nil, &resp); err != nil {
		return "", err
	}
	if resp.State == "terminated" {
		return "", domain.ErrNotFound
	}
	return resp.State, nil
}

func (c *Client) DisableSandboxTimeout(ctx context.Context, externalSandboxID string) error {
	return c.doControlJSON(ctx, http.MethodPost, "/sandboxes/"+externalSandboxID+"/timeout", map[string]int{"timeout": -1}, nil)
}

func (c *Client) PauseSandbox(ctx context.Context, externalSandboxID string) (string, error) {
	var resp struct {
		SnapshotID string `json:"snapshotID"`
		ID         string `json:"snapshot_id"`
	}
	if err := c.doControlJSON(ctx, http.MethodPost, "/sandboxes/"+externalSandboxID+"/pause", map[string]any{}, &resp); err != nil {
		return "", err
	}
	if resp.SnapshotID != "" {
		return resp.SnapshotID, nil
	}
	return resp.ID, nil
}

func (c *Client) ResumeSandbox(ctx context.Context, externalSandboxID, snapshotID string, timeoutSec int) (string, error) {
	body := map[string]any{
		"timeout": timeoutSec,
	}
	if snapshotID != "" {
		body["snapshotID"] = snapshotID
	}
	var resp struct {
		SandboxID string `json:"sandboxID"`
		ID        string `json:"id"`
	}
	if err := c.doControlJSON(ctx, http.MethodPost, "/sandboxes/"+externalSandboxID+"/resume", body, &resp); err != nil {
		return "", err
	}
	if resp.SandboxID != "" {
		return resp.SandboxID, nil
	}
	if resp.ID != "" {
		return resp.ID, nil
	}
	return externalSandboxID, nil
}

func (c *Client) DeleteSandbox(ctx context.Context, externalSandboxID string) error {
	return c.doControlJSON(ctx, http.MethodDelete, "/sandboxes/"+externalSandboxID, nil, nil)
}

func (c *Client) doControlJSON(ctx context.Context, method, path string, reqBody, respOut any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(b)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, c.apiURL+path, bodyReader)
	if err != nil {
		return err
	}
	if reqBody != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	if c.apiKey != "" {
		httpReq.Header.Set("X-API-Key", c.apiKey)
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("cubesandbox control %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return fmt.Errorf("cubesandbox control %s %s status %d: %w", method, path, resp.StatusCode, domain.ErrNotFound)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("cubesandbox control %s %s status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if respOut != nil && len(bytes.TrimSpace(raw)) > 0 {
		return json.Unmarshal(raw, respOut)
	}
	return nil
}

// ===== Data Plane: CubeProxy -> Guest yuki-sandboxd (:49990) =====

func (c *Client) guestEndpoint(externalSandboxID, subPath string) string {
	return fmt.Sprintf("%s/sandbox/%s/%d%s", c.proxyURL, externalSandboxID, c.daemonPort, subPath)
}

func (c *Client) doGuestJSON(ctx context.Context, target sandbox.GuestTarget, subPath string, reqBody, respOut any) error {
	b, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}
	return c.doGuestRequest(ctx, http.MethodPost, target, subPath, b, respOut)
}

func (c *Client) doGuestRequest(ctx context.Context, method string, target sandbox.GuestTarget, subPath string, body []byte, respOut any) error {
	url := c.guestEndpoint(target.ExternalSandboxID, subPath)
	// CubeAPI reports a sandbox as created as soon as envd passes the template
	// probe, while yuki-sandboxd only starts after the entrypoint receives the
	// per-sandbox token and sets up TUN/hev-socks5-tunnel. CubeProxy returns 502 during that
	// window, so retry briefly instead of surfacing a readiness race.
	deadline := time.Now().Add(30 * time.Second)
	for {
		httpReq, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
		if err != nil {
			return err
		}
		if len(body) > 0 {
			httpReq.Header.Set("Content-Type", "application/json")
		}
		if target.AuthToken != "" {
			httpReq.Header.Set("Authorization", "Bearer "+target.AuthToken)
		}
		if c.apiKey != "" {
			httpReq.Header.Set("X-Cube-API-Key", c.apiKey)
		}

		resp, err := c.httpClient.Do(httpReq)
		if err != nil {
			return fmt.Errorf("yuki-sandboxd %s: %w", subPath, err)
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
		resp.Body.Close()

		if resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusGatewayTimeout {
			if time.Now().Before(deadline) {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(500 * time.Millisecond):
					continue
				}
			}
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("yuki-sandboxd %s status %d: %s", subPath, resp.StatusCode, strings.TrimSpace(string(raw)))
		}
		if respOut != nil && len(bytes.TrimSpace(raw)) > 0 {
			return json.Unmarshal(raw, respOut)
		}
		return nil
	}
}

func (c *Client) ListAVCDenials(ctx context.Context, target sandbox.GuestTarget) ([]string, error) {
	var out struct {
		Denials []string `json:"denials"`
	}
	err := c.doGuestRequest(ctx, http.MethodGet, target, "/v1/security/avc", nil, &out)
	return out.Denials, err
}

func (c *Client) OpenShell(ctx context.Context, target sandbox.GuestTarget, cwd string, env map[string]string) (sandbox.ShellOpenResult, error) {
	var out sandboxd.OpenShellResponse
	err := c.doGuestJSON(ctx, target, "/v1/shells", sandboxd.OpenShellRequest{Cwd: cwd, Env: env}, &out)
	return sandbox.ShellOpenResult{SessionID: out.SessionID, Cwd: out.Cwd, State: out.State}, err
}

func (c *Client) ExecShell(ctx context.Context, target sandbox.GuestTarget, sessionID, command, mode string, timeoutMS int) (sandbox.ShellExecResult, error) {
	var out sandboxd.ExecShellResponse
	err := c.doGuestJSON(ctx, target, "/v1/shells/"+sessionID+"/exec", sandboxd.ExecShellRequest{
		Command:   command,
		Mode:      mode,
		TimeoutMS: timeoutMS,
	}, &out)
	return sandbox.ShellExecResult{
		SessionID:  out.SessionID,
		ExecID:     out.ExecID,
		Status:     out.Status,
		ExitCode:   out.ExitCode,
		Cwd:        out.Cwd,
		Output:     out.Output,
		NextOffset: out.NextOffset,
		Truncated:  out.Truncated,
	}, err
}

func (c *Client) PollShell(ctx context.Context, target sandbox.GuestTarget, sessionID string, offset int64, waitMS, maxBytes int) (sandbox.ShellPollResult, error) {
	var out sandboxd.PollShellResponse
	err := c.doGuestJSON(ctx, target, "/v1/shells/"+sessionID+"/poll", sandboxd.PollShellRequest{
		Offset:   offset,
		WaitMS:   waitMS,
		MaxBytes: maxBytes,
	}, &out)
	return sandbox.ShellPollResult{
		SessionID:  out.SessionID,
		ExecID:     out.ExecID,
		Status:     out.Status,
		ExitCode:   out.ExitCode,
		Cwd:        out.Cwd,
		Output:     out.Output,
		NextOffset: out.NextOffset,
		EOF:        out.EOF,
	}, err
}

func (c *Client) InteractShell(ctx context.Context, target sandbox.GuestTarget, sessionID, input, signal string, closeSession bool) error {
	return c.doGuestJSON(ctx, target, "/v1/shells/"+sessionID+"/interact", sandboxd.InteractShellRequest{
		Input:  input,
		Signal: signal,
		Close:  closeSession,
	}, nil)
}

func (c *Client) ReadFile(ctx context.Context, target sandbox.GuestTarget, path string, startLine, endLine, maxBytes int) (sandbox.FileReadResult, error) {
	var out sandboxd.ReadFileResponse
	err := c.doGuestJSON(ctx, target, "/v1/files/read", sandboxd.ReadFileRequest{
		Path:      path,
		StartLine: startLine,
		EndLine:   endLine,
		MaxBytes:  maxBytes,
	}, &out)
	return sandbox.FileReadResult{
		Path:       out.Path,
		Content:    out.Content,
		StartLine:  out.StartLine,
		EndLine:    out.EndLine,
		TotalLines: out.TotalLines,
		SizeBytes:  out.SizeBytes,
		SHA256:     out.SHA256,
		Truncated:  out.Truncated,
	}, err
}

func (c *Client) ListFiles(ctx context.Context, target sandbox.GuestTarget, path, glob string, maxEntries int) (sandbox.FileListResult, error) {
	var out sandboxd.ListFilesResponse
	err := c.doGuestJSON(ctx, target, "/v1/files/list", sandboxd.ListFilesRequest{
		Path:       path,
		Glob:       glob,
		MaxEntries: maxEntries,
	}, &out)
	entries := make([]sandbox.FileEntry, 0, len(out.Entries))
	for _, e := range out.Entries {
		entries = append(entries, sandbox.FileEntry{Path: e.Path, IsDir: e.IsDir, SizeBytes: e.SizeBytes})
	}
	return sandbox.FileListResult{Entries: entries, Truncated: out.Truncated}, err
}

func (c *Client) WriteFile(ctx context.Context, target sandbox.GuestTarget, path, content string) (sandbox.FileWriteResult, error) {
	var out sandboxd.WriteFileResponse
	err := c.doGuestJSON(ctx, target, "/v1/files/write", sandboxd.WriteFileRequest{Path: path, Content: content}, &out)
	return sandbox.FileWriteResult{Path: out.Path, SizeBytes: out.SizeBytes, SHA256: out.SHA256}, err
}

func (c *Client) EditFile(ctx context.Context, target sandbox.GuestTarget, path string, edits []sandbox.TextEdit, expectedSHA256 string) (sandbox.FileEditResult, error) {
	ed := make([]sandboxd.TextEdit, 0, len(edits))
	for _, e := range edits {
		ed = append(ed, sandboxd.TextEdit{OldText: e.OldText, NewText: e.NewText})
	}
	var out sandboxd.EditFileResponse
	err := c.doGuestJSON(ctx, target, "/v1/files/edit", sandboxd.EditFileRequest{
		Path:           path,
		Edits:          ed,
		ExpectedSHA256: expectedSHA256,
	}, &out)
	return sandbox.FileEditResult{
		Path:         out.Path,
		SizeBytes:    out.SizeBytes,
		SHA256:       out.SHA256,
		EditsApplied: out.EditsApplied,
	}, err
}

func (c *Client) ImportFile(ctx context.Context, target sandbox.GuestTarget, downloadURL, targetPath, expectedSHA256 string, expectedSize int64) (int64, string, string, error) {
	var out sandboxd.ImportFileResponse
	importClient := *c.httpClient
	importClient.Timeout = sandboxd.ImportTimeout + 30*time.Second
	guest := *c
	guest.httpClient = &importClient
	err := guest.doGuestJSON(ctx, target, "/v1/files/import", sandboxd.ImportFileRequest{
		DownloadURL:    downloadURL,
		TargetPath:     targetPath,
		ExpectedSHA256: expectedSHA256,
		MaxBytes:       expectedSize,
		ExpectedSize:   &expectedSize,
	}, &out)
	return out.SizeBytes, out.SHA256, out.Path, err
}

func (c *Client) ExportFile(ctx context.Context, target sandbox.GuestTarget, sourcePath, uploadURL, contentType string, maxBytes int64) (int64, string, string, error) {
	var out sandboxd.ExportFileResponse
	err := c.doGuestJSON(ctx, target, "/v1/files/export", sandboxd.ExportFileRequest{
		SourcePath:  sourcePath,
		UploadURL:   uploadURL,
		ContentType: contentType,
		MaxBytes:    maxBytes,
	}, &out)
	return out.SizeBytes, out.SHA256, out.ContentType, err
}

func (c *Client) RunPlaywright(ctx context.Context, target sandbox.GuestTarget, in sandbox.PlaywrightRequest) (sandbox.PlaywrightResult, error) {
	var out sandbox.PlaywrightResult
	err := c.doGuestJSON(ctx, target, "/v1/browser", in, &out)
	return out, err
}
