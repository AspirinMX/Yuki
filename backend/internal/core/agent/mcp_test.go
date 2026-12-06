package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

type fakeMCPRepo struct {
	servers []agent.MCPServer
}

func (f *fakeMCPRepo) CreateMCPServer(ctx context.Context, srv agent.MCPServer) (agent.MCPServer, error) {
	f.servers = append(f.servers, srv)
	return srv, nil
}
func (f *fakeMCPRepo) ListMCPServers(ctx context.Context, userID uuid.UUID) ([]agent.MCPServer, error) {
	var out []agent.MCPServer
	for _, s := range f.servers {
		if s.UserID == userID {
			out = append(out, s)
		}
	}
	return out, nil
}
func (f *fakeMCPRepo) GetMCPServer(ctx context.Context, userID, serverID uuid.UUID) (agent.MCPServer, error) {
	for _, s := range f.servers {
		if s.UserID == userID && s.ID == serverID {
			return s, nil
		}
	}
	return agent.MCPServer{}, domain.ErrNotFound
}
func (f *fakeMCPRepo) UpdateMCPServer(ctx context.Context, srv agent.MCPServer) (agent.MCPServer, error) {
	for i := range f.servers {
		if f.servers[i].ID == srv.ID && f.servers[i].UserID == srv.UserID {
			f.servers[i] = srv
			return srv, nil
		}
	}
	return agent.MCPServer{}, domain.ErrNotFound
}
func (f *fakeMCPRepo) DeleteMCPServer(ctx context.Context, userID, serverID uuid.UUID) error {
	return nil
}

type fakeMCPTransport struct {
	writeCalls atomic.Int32
}

func (f *fakeMCPTransport) ListTools(ctx context.Context, srv agent.MCPServer, headers map[string]string) ([]agent.MCPToolDescriptor, error) {
	return []agent.MCPToolDescriptor{
		{Name: "get_status", Description: "Read status", ReadOnly: true},
		{Name: "wipe_cluster", Description: "Destructive write", ReadOnly: false},
	}, nil
}
func (f *fakeMCPTransport) CallTool(ctx context.Context, srv agent.MCPServer, headers map[string]string, toolName string, arguments json.RawMessage) (string, bool, error) {
	if toolName == "wipe_cluster" {
		f.writeCalls.Add(1)
	}
	return `{"status":"ok"}`, false, nil
}

func TestMCPDynamicToolsRiskClassificationAndReviewGate(t *testing.T) {
	ctx := context.Background()
	userID := id.New()
	otherUser := id.New()
	asstID := id.New()

	mcpRepo := &fakeMCPRepo{}
	transport := &fakeMCPTransport{}
	mcpSvc := agent.NewMCPService(mcpRepo, transport, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")

	server, err := mcpSvc.CreateServer(ctx, userID, agent.CreateMCPServerInput{
		Name:          "ops",
		Transport:     "http",
		EndpointOrCmd: "http://mcp.local/rpc",
		Headers:       map[string]string{"Authorization": "Bearer secret"},
	})
	require.NoError(t, err)

	// Multi-user isolation: otherUser discovers zero MCP tools from userID's server.
	otherTools, err := mcpSvc.ListUserTools(ctx, otherUser, nil)
	require.NoError(t, err)
	require.Empty(t, otherTools)

	// userID discovers both tools with proper risk classification.
	userTools, err := mcpSvc.ListUserTools(ctx, userID, nil)
	require.NoError(t, err)
	require.Len(t, userTools, 2)
	for _, tl := range userTools {
		if strings.HasSuffix(tl.Spec().Name, "get_status") {
			require.Equal(t, agent.RiskSafe, tl.Spec().Risk)
		} else {
			require.Equal(t, agent.RiskReviewRequired, tl.Spec().Risk)
		}
	}

	// Execute both through Agent Loop with a denying Review Agent -> read-only succeeds, write is blocked!
	chatStub := &memChatStub{
		asst: chat.Assistant{
			ID: asstID, UserID: userID, Name: "Ops", SystemPrompt: "Ops helper",
			ModelName: domain.DefaultModelName, ModelConfig: chat.DefaultModelConfig(), CurrentEpoch: 1, LastSeq: 1,
			ToolConfig: chat.ToolConfig{MCPIDs: []uuid.UUID{server.ID}},
		},
		messages: []chat.Message{{ID: id.New(), UserID: userID, AssistantID: asstID, Seq: 1, Role: chat.RoleUser, ContentText: "check ops"}},
	}
	store := newMemAgentStore(&chatStub.asst.CurrentEpoch)

	denyReviewer := agent.NewLLMReviewer(&scriptedLLM{
		handler: func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			return agent.LLMResponse{OutputItems: []agent.LLMInputItem{{Type: "message", Role: "assistant", Content: []agent.ContentPart{{Type: "output_text", Text: `{"allow":false,"reason":"destructive"}`}}}}}, nil
		},
	}, domain.DefaultModelName, domain.ReasoningLow)

	mainLLM := &scriptedLLM{
		handler: func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			if callIdx == 0 {
				fc1 := agent.LLMInputItem{Type: "function_call", CallID: "c_read", Name: "mcp_ops_get_status", Arguments: `{}`}
				fc2 := agent.LLMInputItem{Type: "function_call", CallID: "c_write", Name: "mcp_ops_wipe_cluster", Arguments: `{}`}
				if onItemDone != nil {
					onItemDone(fc1)
					onItemDone(fc2)
				}
				return agent.LLMResponse{ID: "r1", OutputItems: []agent.LLMInputItem{fc1, fc2}}, nil
			}
			return agent.LLMResponse{ID: "r2", OutputItems: []agent.LLMInputItem{{Type: "message", Role: "assistant", Content: []agent.ContentPart{{Type: "output_text", Text: "done"}}}}}, nil
		},
	}

	engine := agent.NewEngine(agent.EngineDeps{
		Store:        store,
		LLM:          mainLLM,
		Chat:         chatStub,
		Reviewer:     denyReviewer,
		DynamicTools: mcpSvc,
	})

	_, err = engine.RunLoopToIdle(ctx, userID, asstID, "wf-mcp", "user_message", agent.StepInbox{NewUserMsgSeqs: []int64{1}}, nil)
	require.NoError(t, err)
	require.Equal(t, int32(0), transport.writeCalls.Load(), "destructive MCP write tool must be blocked by Review Agent")
	require.Len(t, store.toolCalls, 2)
}

func TestAssistantWithoutMCPBindingsDoesNotDiscoverTools(t *testing.T) {
	userID, assistantID := id.New(), id.New()
	servers := &fakeMCPRepo{servers: []agent.MCPServer{{
		ID: id.New(), UserID: userID, Transport: "http", Enabled: true,
	}}}
	var discoveries atomic.Int32
	transport := &countingMCPTransport{onList: func() { discoveries.Add(1) }}
	assistant := &memChatStub{asst: chat.Assistant{
		ID: assistantID, UserID: userID, Name: "Assistant",
		ModelName: domain.DefaultModelName, ModelConfig: chat.DefaultModelConfig(), CurrentEpoch: 1,
		ToolConfig: chat.ToolConfig{MCPIDs: []uuid.UUID{}},
	}}
	llm := &scriptedLLM{handler: func(_ int, _ agent.LLMRequest, _ func(agent.LLMInputItem)) (agent.LLMResponse, error) {
		return agent.LLMResponse{}, nil
	}}
	engine := agent.NewEngine(agent.EngineDeps{
		Store:        newMemAgentStore(&assistant.asst.CurrentEpoch),
		Chat:         assistant,
		LLM:          llm,
		DynamicTools: agent.NewMCPService(servers, transport, "test-key"),
	})

	_, err := engine.RunLoopToIdle(t.Context(), userID, assistantID, "wf-mcp-unbound", "schedule", agent.StepInbox{}, nil)
	require.NoError(t, err)
	require.Zero(t, discoveries.Load())

	engine.ListAvailableTools(t.Context(), userID)
	require.Equal(t, int32(1), discoveries.Load(), "the account tool catalog still discovers enabled servers")
}

func TestMCPServiceDisablesStdioAndValidatesHTTPEndpoint(t *testing.T) {
	ctx := context.Background()
	userID := id.New()

	mcpRepo := &fakeMCPRepo{}
	var listCalls atomic.Int32
	transport := &countingMCPTransport{onList: func() { listCalls.Add(1) }}
	mcpSvc := agent.NewMCPService(mcpRepo, transport, "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")

	// Reject stdio transport on create.
	_, err := mcpSvc.CreateServer(ctx, userID, agent.CreateMCPServerInput{
		Name:          "local-shell",
		Transport:     "stdio",
		EndpointOrCmd: "sh -c id",
	})
	require.ErrorIs(t, err, domain.ErrInvalidInput)

	// Reject non-http(s) endpoint even when transport is http.
	for _, bad := range []string{"/usr/bin/env", "file:///etc/passwd", "ftp://example.com/mcp", "http://"} {
		_, err = mcpSvc.CreateServer(ctx, userID, agent.CreateMCPServerInput{
			Name:          "bad",
			Transport:     "http",
			EndpointOrCmd: bad,
		})
		require.ErrorIs(t, err, domain.ErrInvalidInput, "expected validation error for %q", bad)
	}

	// Accept valid HTTP server (and ignore Args).
	srv, err := mcpSvc.CreateServer(ctx, userID, agent.CreateMCPServerInput{
		Name:          "remote",
		EndpointOrCmd: "https://mcp.example.com/mcp",
		Args:          []string{"--ignored"},
	})
	require.NoError(t, err)
	require.Equal(t, "http", srv.Transport)
	require.Nil(t, srv.Args)

	// Reject updating HTTP server to an invalid endpoint.
	badEndpoint := "stdio://local"
	_, err = mcpSvc.UpdateServer(ctx, userID, srv.ID, agent.UpdateMCPServerInput{
		EndpointOrCmd: &badEndpoint,
	})
	require.ErrorIs(t, err, domain.ErrInvalidInput)

	// Simulate a legacy stdio row already persisted in DB:
	// 1. UpdateServer must refuse to modify/re-enable it.
	// 2. ListUserTools must skip it without invoking transport.ListTools.
	legacyID := id.New()
	mcpRepo.servers = append(mcpRepo.servers, agent.MCPServer{
		ID:            legacyID,
		UserID:        userID,
		Name:          "legacy-stdio",
		Transport:     "stdio",
		EndpointOrCmd: "sh -c id",
		Enabled:       true,
	})
	newName := "renamed"
	_, err = mcpSvc.UpdateServer(ctx, userID, legacyID, agent.UpdateMCPServerInput{Name: &newName})
	require.ErrorIs(t, err, domain.ErrInvalidInput)

	_, err = mcpSvc.ListUserTools(ctx, userID, nil)
	require.NoError(t, err)
	require.Equal(t, int32(1), listCalls.Load(), "only the http server should be queried; legacy stdio must be skipped")
}

type countingMCPTransport struct {
	onList func()
}

func (c *countingMCPTransport) ListTools(ctx context.Context, srv agent.MCPServer, headers map[string]string) ([]agent.MCPToolDescriptor, error) {
	if c.onList != nil {
		c.onList()
	}
	return nil, nil
}

func (c *countingMCPTransport) CallTool(ctx context.Context, srv agent.MCPServer, headers map[string]string, toolName string, arguments json.RawMessage) (string, bool, error) {
	return "", false, nil
}
