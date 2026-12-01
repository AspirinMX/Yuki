package mcp_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	adaptermcp "github.com/AspirinMX/dot/internal/adapter/mcp"
	"github.com/AspirinMX/dot/internal/core/agent"
)

func TestMCPClientListAndCallTools(t *testing.T) {
	var seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		var req struct {
			ID     int64           `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		switch req.Method {
		case "tools/list":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"tools": []map[string]any{
						{
							"name":        "list_issues",
							"description": "List GitHub issues",
							"inputSchema": map[string]any{"type": "object"},
							"annotations": map[string]any{"readOnlyHint": true},
						},
						{
							"name":        "delete_repo",
							"description": "Delete a repository",
							"inputSchema": map[string]any{"type": "object"},
						},
					},
				},
			})
		case "tools/call":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"content": []map[string]any{
						{"type": "text", "text": "issue #1: hello"},
					},
					"isError": false,
				},
			})
		}
	}))
	defer srv.Close()

	client := adaptermcp.NewClient(5 * time.Second)
	mcpSrv := agent.MCPServer{Name: "github", Transport: "http", EndpointOrCmd: srv.URL}
	headers := map[string]string{"Authorization": "Bearer gh_tok"}

	tools, err := client.ListTools(context.Background(), mcpSrv, headers)
	require.NoError(t, err)
	require.Equal(t, "Bearer gh_tok", seenAuth)
	require.Len(t, tools, 2)
	require.True(t, tools[0].ReadOnly)
	require.False(t, tools[1].ReadOnly)

	out, isErr, err := client.CallTool(context.Background(), mcpSrv, headers, "list_issues", json.RawMessage(`{}`))
	require.NoError(t, err)
	require.False(t, isErr)
	require.Equal(t, "issue #1: hello", out)
}
