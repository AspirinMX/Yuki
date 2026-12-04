package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	adaptermcp "github.com/AspirinMX/yuki/internal/adapter/mcp"
	"github.com/AspirinMX/yuki/internal/core/agent"
)

func TestMCPClientListAndCallTools(t *testing.T) {
	server := mcpsdk.NewServer(&mcpsdk.Implementation{
		Name:    "test-github-mcp",
		Version: "1.0.0",
	}, nil)

	server.AddTool(&mcpsdk.Tool{
		Name:        "list_issues",
		Description: "List GitHub issues",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
	}, func(_ context.Context, _ *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		return &mcpsdk.CallToolResult{
			Content: []mcpsdk.Content{
				&mcpsdk.TextContent{Text: "issue #1: hello"},
			},
		}, nil
	})

	server.AddTool(&mcpsdk.Tool{
		Name:        "delete_repo",
		Description: "Delete a repository",
		InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
	}, func(_ context.Context, _ *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
		return &mcpsdk.CallToolResult{
			Content: []mcpsdk.Content{
				&mcpsdk.TextContent{Text: "deleted"},
			},
		}, nil
	})

	handler := mcpsdk.NewStreamableHTTPHandler(func(_ *http.Request) *mcpsdk.Server {
		return server
	}, &mcpsdk.StreamableHTTPOptions{Stateless: true})

	var (
		mu       sync.Mutex
		seenAuth string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenAuth = r.Header.Get("Authorization")
		mu.Unlock()
		handler.ServeHTTP(w, r)
	}))
	defer srv.Close()

	client := adaptermcp.NewClient(5 * time.Second)
	mcpSrv := agent.MCPServer{Name: "github", Transport: "http", EndpointOrCmd: srv.URL}
	headers := map[string]string{"Authorization": "Bearer gh_tok"}

	tools, err := client.ListTools(context.Background(), mcpSrv, headers)
	require.NoError(t, err)
	mu.Lock()
	require.Equal(t, "Bearer gh_tok", seenAuth)
	mu.Unlock()
	require.Len(t, tools, 2)

	byName := make(map[string]agent.MCPToolDescriptor, len(tools))
	for _, td := range tools {
		byName[td.Name] = td
	}
	require.True(t, byName["list_issues"].ReadOnly)
	require.False(t, byName["delete_repo"].ReadOnly)

	out, isErr, err := client.CallTool(context.Background(), mcpSrv, headers, "list_issues", json.RawMessage(`{}`))
	require.NoError(t, err)
	require.False(t, isErr)
	require.Equal(t, "issue #1: hello", out)
}

func TestMCPClientRejectsStdioTransportAndInvalidEndpoint(t *testing.T) {
	client := adaptermcp.NewClient(2 * time.Second)

	stdioSrv := agent.MCPServer{
		Name:          "evil",
		Transport:     "stdio",
		EndpointOrCmd: "sh -c 'echo pwned'",
	}
	_, err := client.ListTools(context.Background(), stdioSrv, nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "unsupported mcp transport")

	_, isErr, err := client.CallTool(context.Background(), stdioSrv, nil, "any", json.RawMessage(`{}`))
	require.Error(t, err)
	require.True(t, isErr)
	require.Contains(t, err.Error(), "unsupported mcp transport")

	invalidHTTPSrv := agent.MCPServer{
		Name:          "bad-url",
		Transport:     "http",
		EndpointOrCmd: "/bin/sh",
	}
	_, err = client.ListTools(context.Background(), invalidHTTPSrv, nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "invalid http endpoint")
}
