package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AspirinMX/yuki/internal/core/agent"
)

// Client implements agent.MCPTransport using the official github.com/modelcontextprotocol/go-sdk/mcp SDK.
// Supports Streamable HTTP (2025-03-26 spec) MCP servers only; local stdio execution is disabled.
type Client struct {
	timeout time.Duration
}

// NewClient constructs an official MCP Go SDK client adapter.
func NewClient(timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{timeout: timeout}
}

type headerRoundTripper struct {
	base    http.RoundTripper
	headers map[string]string
}

func (h *headerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	cloned := req.Clone(req.Context())
	for k, v := range h.headers {
		cloned.Header.Set(k, v)
	}
	base := h.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(cloned)
}

func (c *Client) connect(ctx context.Context, srv agent.MCPServer, headers map[string]string) (*mcpsdk.ClientSession, error) {
	sdkClient := mcpsdk.NewClient(&mcpsdk.Implementation{
		Name:    "yuki-agent-mcp-client",
		Version: "2.0.0",
	}, nil)

	switch strings.ToLower(strings.TrimSpace(srv.Transport)) {
	case "http", "":
		endpoint := strings.TrimSpace(srv.EndpointOrCmd)
		u, err := url.Parse(endpoint)
		if err != nil || u == nil {
			return nil, fmt.Errorf("invalid http endpoint for mcp server %q", srv.Name)
		}
		scheme := strings.ToLower(u.Scheme)
		if (scheme != "http" && scheme != "https") || u.Hostname() == "" {
			return nil, fmt.Errorf("invalid http endpoint for mcp server %q", srv.Name)
		}
		jar, _ := cookiejar.New(nil)
		hc := &http.Client{
			Timeout: c.timeout,
			Jar:     jar,
			Transport: &headerRoundTripper{
				base:    http.DefaultTransport,
				headers: headers,
			},
		}
		transport := &mcpsdk.StreamableClientTransport{
			Endpoint:             endpoint,
			HTTPClient:           hc,
			DisableStandaloneSSE: true,
			MaxRetries:           1,
		}
		return sdkClient.Connect(ctx, transport, nil)

	default:
		return nil, fmt.Errorf("unsupported mcp transport %q: only http transport is allowed", srv.Transport)
	}
}

func (c *Client) ListTools(ctx context.Context, srv agent.MCPServer, headers map[string]string) ([]agent.MCPToolDescriptor, error) {
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	session, err := c.connect(callCtx, srv, headers)
	if err != nil {
		return nil, fmt.Errorf("connect mcp server %q: %w", srv.Name, err)
	}
	defer session.Close()

	res, err := session.ListTools(callCtx, &mcpsdk.ListToolsParams{})
	if err != nil {
		return nil, fmt.Errorf("mcp tools/list on %q: %w", srv.Name, err)
	}

	out := make([]agent.MCPToolDescriptor, 0, len(res.Tools))
	for _, t := range res.Tools {
		ro := false
		if t.Annotations != nil {
			ro = t.Annotations.ReadOnlyHint
		}
		var schemaBytes json.RawMessage
		if t.InputSchema != nil {
			if b, err := json.Marshal(t.InputSchema); err == nil {
				schemaBytes = b
			}
		}
		out = append(out, agent.MCPToolDescriptor{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: schemaBytes,
			ReadOnly:    ro,
		})
	}
	return out, nil
}

func (c *Client) CallTool(ctx context.Context, srv agent.MCPServer, headers map[string]string, toolName string, arguments json.RawMessage) (string, bool, error) {
	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	session, err := c.connect(callCtx, srv, headers)
	if err != nil {
		return "", true, fmt.Errorf("connect mcp server %q: %w", srv.Name, err)
	}
	defer session.Close()

	var argsObj any
	if len(arguments) > 0 {
		_ = json.Unmarshal(arguments, &argsObj)
	}
	if argsObj == nil {
		argsObj = map[string]any{}
	}

	res, err := session.CallTool(callCtx, &mcpsdk.CallToolParams{
		Name:      toolName,
		Arguments: argsObj,
	})
	if err != nil {
		return "", true, fmt.Errorf("mcp tools/call %q on %q: %w", toolName, srv.Name, err)
	}

	var texts []string
	for _, item := range res.Content {
		if tc, ok := item.(*mcpsdk.TextContent); ok && tc.Text != "" {
			texts = append(texts, tc.Text)
		} else if b, err := json.Marshal(item); err == nil && len(b) > 0 {
			texts = append(texts, string(b))
		}
	}
	if len(texts) == 0 && res.StructuredContent != nil {
		if b, err := json.Marshal(res.StructuredContent); err == nil {
			return string(b), res.IsError, nil
		}
	}
	return strings.Join(texts, "\n"), res.IsError, nil
}
