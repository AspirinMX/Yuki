// Package e2b is a thin client for the E2B Cloud platform and its envd data
// plane. It intentionally implements only the operations Yuki needs: sandbox
// lifecycle, one-shot command execution, and file streaming.
package e2b

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAPIURL     = "https://api.e2b.app"
	defaultSandboxURL = "https://sandbox.e2b.app"
	envdPort          = 49983
	maxFrameBytes     = 64 << 20
)

// Config configures the E2B client.
type Config struct {
	APIURL     string
	SandboxURL string
	APIKey     string
	Domain     string
	HTTPClient *http.Client
}

// Client talks to E2B Cloud.
type Client struct {
	apiURL     string
	sandboxURL string
	apiKey     string
	domain     string
	httpClient *http.Client
}

// Sandbox is the subset of E2B sandbox state Yuki persists and displays.
type Sandbox struct {
	ID                 string    `json:"sandbox_id"`
	TemplateID         string    `json:"template_id"`
	State              string    `json:"state"`
	EnvdAccessToken    string    `json:"-"`
	TrafficAccessToken string    `json:"-"`
	Domain             string    `json:"-"`
	EndAt              time.Time `json:"end_at"`
	CPUCount           int       `json:"cpu_count"`
	MemoryMB           int       `json:"memory_mb"`
}

// NetworkConfig is the E2B sandbox network policy Yuki uses.
type NetworkConfig struct {
	AllowPublicTraffic   *bool        `json:"allowPublicTraffic,omitempty"`
	ExposeLocalhostPorts *bool        `json:"exposeLocalhostPorts,omitempty"`
	AllowOut             []string     `json:"allowOut,omitempty"`
	DenyOut              []string     `json:"denyOut,omitempty"`
	EgressProxy          *EgressProxy `json:"egressProxy,omitempty"`
}

// EgressProxy configures E2B BYOP SOCKS5.
type EgressProxy struct {
	Address  string    `json:"address"`
	Username string    `json:"username,omitempty"`
	Password string    `json:"password,omitempty"`
	TLS      *ProxyTLS `json:"tls,omitempty"`
}

// ProxyTLS enables TLS for the E2B-to-proxy hop.
type ProxyTLS struct {
	Enabled    bool   `json:"enabled"`
	ServerName string `json:"serverName,omitempty"`
}

// CreateRequest is the platform create payload.
type CreateRequest struct {
	TemplateID      string
	Timeout         time.Duration
	CPUCount        int
	MemoryMB        int
	Metadata        map[string]string
	Network         NetworkConfig
	AutoPause       bool
	PausedRetention time.Duration
}

// CommandResult is a completed envd command.
type CommandResult struct {
	PID      int
	Stdout   string
	Stderr   string
	ExitCode int
	Status   string
}

// New constructs a client.
func New(cfg Config) *Client {
	apiURL := strings.TrimRight(strings.TrimSpace(cfg.APIURL), "/")
	if apiURL == "" {
		apiURL = defaultAPIURL
	}
	sandboxURL := strings.TrimRight(strings.TrimSpace(cfg.SandboxURL), "/")
	if sandboxURL == "" {
		sandboxURL = defaultSandboxURL
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 0}
	}
	return &Client{
		apiURL:     apiURL,
		sandboxURL: sandboxURL,
		apiKey:     strings.TrimSpace(cfg.APIKey),
		domain:     strings.TrimSpace(cfg.Domain),
		httpClient: hc,
	}
}

// Configured reports whether an API key is present.
func (c *Client) Configured() bool { return c != nil && c.apiKey != "" }

// GetHost returns the public host for a sandbox port.
func (c *Client) GetHost(sandboxID string, port int) string {
	domain := c.domain
	if domain == "" {
		domain = "e2b.app"
	}
	return fmt.Sprintf("%d-%s.%s", port, sandboxID, domain)
}

type apiSandbox struct {
	SandboxID          string    `json:"sandboxID"`
	TemplateID         string    `json:"templateID"`
	State              string    `json:"state"`
	EnvdAccessToken    string    `json:"envdAccessToken"`
	TrafficAccessToken string    `json:"trafficAccessToken"`
	Domain             string    `json:"domain"`
	EndAt              time.Time `json:"endAt"`
	CPUCount           int       `json:"cpuCount"`
	MemoryMB           int       `json:"memoryMB"`
}

func (s apiSandbox) toSandbox() Sandbox {
	state := s.State
	if state == "" {
		state = "running"
	}
	return Sandbox{
		ID:                 s.SandboxID,
		TemplateID:         s.TemplateID,
		State:              state,
		EnvdAccessToken:    s.EnvdAccessToken,
		TrafficAccessToken: s.TrafficAccessToken,
		Domain:             s.Domain,
		EndAt:              s.EndAt,
		CPUCount:           s.CPUCount,
		MemoryMB:           s.MemoryMB,
	}
}

// Create creates a sandbox and returns its envd token.
func (c *Client) Create(ctx context.Context, req CreateRequest) (Sandbox, error) {
	if !c.Configured() {
		return Sandbox{}, errors.New("e2b api key is not configured")
	}
	if strings.TrimSpace(req.TemplateID) == "" {
		return Sandbox{}, errors.New("e2b template id is required")
	}
	if req.Timeout <= 0 {
		req.Timeout = 15 * time.Minute
	}
	body := map[string]any{
		"templateID": req.TemplateID,
		"timeout":    int(req.Timeout.Seconds()),
		"autoPause":  req.AutoPause,
	}
	// CPU and memory are fixed by the template. Sending cpuCount/memoryMB
	// requires E2B resizable templates, which are a private beta and are
	// rejected on Hobby projects (sandbox_cpu_count_disabled).
	if len(req.Metadata) > 0 {
		body["metadata"] = req.Metadata
	}
	if req.Network.AllowPublicTraffic != nil || req.Network.ExposeLocalhostPorts != nil || req.Network.EgressProxy != nil || len(req.Network.AllowOut) > 0 || len(req.Network.DenyOut) > 0 {
		body["network"] = req.Network
	}
	if req.PausedRetention > 0 {
		body["pausedRetentionSeconds"] = int(req.PausedRetention.Seconds())
	}
	var out apiSandbox
	if err := c.doJSON(ctx, http.MethodPost, "/v2/sandboxes", body, &out); err != nil {
		return Sandbox{}, err
	}
	if out.SandboxID == "" {
		return Sandbox{}, errors.New("e2b create returned empty sandbox id")
	}
	return out.toSandbox(), nil
}

// Get returns current sandbox state.
func (c *Client) Get(ctx context.Context, sandboxID string) (Sandbox, error) {
	var out apiSandbox
	if err := c.doJSON(ctx, http.MethodGet, "/sandboxes/"+url.PathEscape(sandboxID), nil, &out); err != nil {
		return Sandbox{}, err
	}
	return out.toSandbox(), nil
}

// Connect resumes a paused sandbox (or refreshes a running one) and returns the
// envd token needed for commands and files.
func (c *Client) Connect(ctx context.Context, sandboxID string, timeout time.Duration) (Sandbox, error) {
	body := map[string]any{}
	if timeout > 0 {
		body["timeout"] = int(timeout.Seconds())
	}
	var out apiSandbox
	if err := c.doJSON(ctx, http.MethodPost, "/v2/sandboxes/"+url.PathEscape(sandboxID)+"/connect", body, &out); err != nil {
		return Sandbox{}, err
	}
	return out.toSandbox(), nil
}

// SetTimeout resets the sandbox expiration.
func (c *Client) SetTimeout(ctx context.Context, sandboxID string, timeout time.Duration) error {
	if timeout <= 0 {
		return errors.New("timeout must be positive")
	}
	return c.doJSON(ctx, http.MethodPost, "/sandboxes/"+url.PathEscape(sandboxID)+"/timeout", map[string]any{"timeout": int(timeout.Seconds())}, nil)
}

// Pause pauses a running sandbox. It treats an already-paused sandbox as success.
func (c *Client) Pause(ctx context.Context, sandboxID string) error {
	err := c.doJSON(ctx, http.MethodPost, "/sandboxes/"+url.PathEscape(sandboxID)+"/pause", map[string]any{}, nil)
	if err == nil {
		return nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
		return nil
	}
	return err
}

// Kill deletes a sandbox. It treats a missing sandbox as success.
func (c *Client) Kill(ctx context.Context, sandboxID string) error {
	err := c.doJSON(ctx, http.MethodDelete, "/sandboxes/"+url.PathEscape(sandboxID), nil, nil)
	if err == nil {
		return nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return nil
	}
	return err
}

// Run executes a one-shot bash command through envd's Connect API.
func (c *Client) Run(ctx context.Context, sandboxID, envdToken, command, cwd string, env map[string]string) (CommandResult, error) {
	if strings.TrimSpace(command) == "" {
		return CommandResult{}, errors.New("command is required")
	}
	payload := map[string]any{
		"process": map[string]any{
			"cmd":  "/bin/bash",
			"args": []string{"-lc", command},
			"envs": env,
		},
		"stdin": false,
	}
	if cwd != "" {
		payload["process"].(map[string]any)["cwd"] = cwd
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return CommandResult{}, err
	}
	frame := make([]byte, 5+len(raw))
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(raw)))
	copy(frame[5:], raw)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.sandboxURL+"/process.Process/Start", bytes.NewReader(frame))
	if err != nil {
		return CommandResult{}, err
	}
	c.setEnvdHeaders(req, sandboxID, envdToken)
	req.Header.Set("Content-Type", "application/connect+json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("Connect-Content-Encoding", "identity")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return CommandResult{}, fmt.Errorf("e2b command: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return CommandResult{}, &APIError{StatusCode: resp.StatusCode, Message: strings.TrimSpace(string(body))}
	}
	return parseProcessStream(resp.Body)
}

func parseProcessStream(r io.Reader) (CommandResult, error) {
	var out CommandResult
	for {
		header := make([]byte, 5)
		if _, err := io.ReadFull(r, header); err != nil {
			if errors.Is(err, io.EOF) {
				return out, nil
			}
			return out, fmt.Errorf("read connect frame: %w", err)
		}
		flags := header[0]
		n := binary.BigEndian.Uint32(header[1:5])
		if n > maxFrameBytes {
			return out, fmt.Errorf("connect frame too large: %d", n)
		}
		payload := make([]byte, n)
		if _, err := io.ReadFull(r, payload); err != nil {
			return out, fmt.Errorf("read connect payload: %w", err)
		}
		if flags&2 != 0 {
			continue
		}
		var envelope struct {
			Event *struct {
				Start *struct {
					PID int `json:"pid"`
				} `json:"start"`
				Data *struct {
					Stdout string `json:"stdout"`
					Stderr string `json:"stderr"`
				} `json:"data"`
				End *struct {
					ExitCode      int    `json:"exitCode"`
					ExitCodeSnake int    `json:"exit_code"`
					Exited        bool   `json:"exited"`
					Status        string `json:"status"`
					Error         string `json:"error"`
				} `json:"end"`
			} `json:"event"`
			Error *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil {
			return out, fmt.Errorf("decode connect frame: %w", err)
		}
		if envelope.Error != nil {
			return out, fmt.Errorf("envd %s: %s", envelope.Error.Code, envelope.Error.Message)
		}
		if envelope.Event == nil {
			continue
		}
		if envelope.Event.Start != nil {
			out.PID = envelope.Event.Start.PID
		}
		if envelope.Event.Data != nil {
			if envelope.Event.Data.Stdout != "" {
				b, err := base64.StdEncoding.DecodeString(envelope.Event.Data.Stdout)
				if err != nil {
					return out, fmt.Errorf("decode stdout: %w", err)
				}
				out.Stdout += string(b)
			}
			if envelope.Event.Data.Stderr != "" {
				b, err := base64.StdEncoding.DecodeString(envelope.Event.Data.Stderr)
				if err != nil {
					return out, fmt.Errorf("decode stderr: %w", err)
				}
				out.Stderr += string(b)
			}
		}
		if envelope.Event.End != nil {
			exitCode := envelope.Event.End.ExitCode
			if exitCode == 0 && envelope.Event.End.ExitCodeSnake != 0 {
				exitCode = envelope.Event.End.ExitCodeSnake
			}
			out.ExitCode = exitCode
			out.Status = envelope.Event.End.Status
			if out.Status == "" && envelope.Event.End.Error != "" {
				out.Status = envelope.Event.End.Error
			}
			if envelope.Event.End.Error != "" && out.ExitCode == 0 {
				return out, errors.New(envelope.Event.End.Error)
			}
			return out, nil
		}
	}
}

// ReadFile reads a whole file from the sandbox.
func (c *Client) ReadFile(ctx context.Context, sandboxID, envdToken, path string) ([]byte, error) {
	body, err := c.OpenFile(ctx, sandboxID, envdToken, path)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return io.ReadAll(body)
}

// OpenFile streams a sandbox file.
func (c *Client) OpenFile(ctx context.Context, sandboxID, envdToken, path string) (io.ReadCloser, error) {
	u := c.sandboxURL + "/files?path=" + url.QueryEscape(path) + "&username=user"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	c.setEnvdHeaders(req, sandboxID, envdToken)
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("e2b read file: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, &APIError{StatusCode: resp.StatusCode, Message: strings.TrimSpace(string(body))}
	}
	return resp.Body, nil
}

// WriteFile writes bytes to a sandbox path, creating parent directories.
func (c *Client) WriteFile(ctx context.Context, sandboxID, envdToken, path string, data []byte) error {
	return c.WriteFileReader(ctx, sandboxID, envdToken, path, bytes.NewReader(data))
}

// WriteFileReader streams a file into the sandbox. E2B envd accepts arbitrary
// request bodies for /files, so large restore archives do not need buffering.
func (c *Client) WriteFileReader(ctx context.Context, sandboxID, envdToken, path string, data io.Reader) error {
	u := c.sandboxURL + "/files?path=" + url.QueryEscape(path) + "&username=user"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, data)
	if err != nil {
		return err
	}
	c.setEnvdHeaders(req, sandboxID, envdToken)
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("e2b write file: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &APIError{StatusCode: resp.StatusCode, Message: strings.TrimSpace(string(body))}
	}
	return nil
}

func (c *Client) setEnvdHeaders(req *http.Request, sandboxID, envdToken string) {
	req.Header.Set("E2b-Sandbox-Id", sandboxID)
	req.Header.Set("E2b-Sandbox-Port", strconv.Itoa(envdPort))
	if envdToken != "" {
		req.Header.Set("X-Access-Token", envdToken)
	}
}

// APIError is an E2B HTTP error.
type APIError struct {
	StatusCode int
	Message    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("e2b http %d: %s", e.StatusCode, e.Message)
}

func (c *Client) doJSON(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.apiURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.apiKey)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("e2b api %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return &APIError{StatusCode: resp.StatusCode, Message: strings.TrimSpace(string(raw))}
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode e2b response: %w", err)
	}
	return nil
}
