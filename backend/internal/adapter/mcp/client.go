package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/AspirinMX/dot/internal/core/agent"
)

// Client implements agent.MCPTransport over JSON-RPC 2.0 Streamable HTTP MCP servers.
type Client struct {
	httpClient *http.Client
	reqSeq     atomic.Int64
}

// NewClient creates an MCP JSON-RPC 2.0 HTTP client.
func NewClient(timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &Client{
		httpClient: &http.Client{Timeout: timeout},
	}
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int64           `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func (c *Client) ListTools(ctx context.Context, srv agent.MCPServer, headers map[string]string) ([]agent.MCPToolDescriptor, error) {
	if srv.Transport != "http" {
		return nil, fmt.Errorf("mcp transport %q not supported in stateless http client", srv.Transport)
	}
	raw, err := c.callRPC(ctx, srv.EndpointOrCmd, headers, "tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Tools []struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"inputSchema"`
			Annotations *struct {
				ReadOnlyHint bool `json:"readOnlyHint"`
			} `json:"annotations,omitempty"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode mcp tools/list: %w", err)
	}
	out := make([]agent.MCPToolDescriptor, 0, len(parsed.Tools))
	for _, t := range parsed.Tools {
		ro := false
		if t.Annotations != nil {
			ro = t.Annotations.ReadOnlyHint
		}
		out = append(out, agent.MCPToolDescriptor{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: t.InputSchema,
			ReadOnly:    ro,
		})
	}
	return out, nil
}

func (c *Client) CallTool(ctx context.Context, srv agent.MCPServer, headers map[string]string, toolName string, arguments json.RawMessage) (string, bool, error) {
	if srv.Transport != "http" {
		return "", true, fmt.Errorf("mcp transport %q not supported in stateless http client", srv.Transport)
	}
	var argsObj any
	if len(arguments) > 0 {
		_ = json.Unmarshal(arguments, &argsObj)
	}
	if argsObj == nil {
		argsObj = map[string]any{}
	}
	raw, err := c.callRPC(ctx, srv.EndpointOrCmd, headers, "tools/call", map[string]any{
		"name":      toolName,
		"arguments": argsObj,
	})
	if err != nil {
		return "", true, err
	}
	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return string(raw), false, nil
	}
	var texts []string
	for _, c := range parsed.Content {
		if c.Text != "" {
			texts = append(texts, c.Text)
		}
	}
	if len(texts) == 0 {
		return string(raw), parsed.IsError, nil
	}
	return strings.Join(texts, "\n"), parsed.IsError, nil
}

func (c *Client) callRPC(ctx context.Context, endpoint string, headers map[string]string, method string, params any) (json.RawMessage, error) {
	payload, err := json.Marshal(rpcRequest{
		JSONRPC: "2.0",
		ID:      c.reqSeq.Add(1),
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mcp %s failed: %w", method, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("mcp %s status %d: %s", method, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var rpcResp rpcResponse
	if err := json.Unmarshal(body, &rpcResp); err != nil {
		return nil, fmt.Errorf("decode mcp json-rpc response: %w", err)
	}
	if rpcResp.Error != nil {
		return nil, fmt.Errorf("mcp error (%d): %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	return rpcResp.Result, nil
}
