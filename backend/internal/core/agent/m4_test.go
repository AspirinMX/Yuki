package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/agent/tools"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/working"
	"github.com/AspirinMX/yuki/pkg/id"
)

type fakeWMRepo struct {
	mu        sync.Mutex
	rev       int64
	sections  map[uuid.UUID]working.Section
	entries   map[uuid.UUID]working.Entry
	changelog []working.ChangelogEntry
}

func newFakeWMRepo() *fakeWMRepo {
	return &fakeWMRepo{
		sections: make(map[uuid.UUID]working.Section),
		entries:  make(map[uuid.UUID]working.Entry),
	}
}
func (m *fakeWMRepo) GetTree(ctx context.Context, userID, assistantID uuid.UUID) (working.Tree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var secs []working.Section
	for _, s := range m.sections {
		if s.UserID == userID && s.AssistantID == assistantID {
			cp := s
			for _, e := range m.entries {
				if e.SectionID == s.ID && !e.IsDeleted {
					cp.Entries = append(cp.Entries, e)
				}
			}
			secs = append(secs, cp)
		}
	}
	return working.Tree{AssistantID: assistantID, LatestRev: m.rev, Sections: secs}, nil
}
func (m *fakeWMRepo) CreateSection(ctx context.Context, sec working.Section, originRunID *uuid.UUID, originStep *int, updatedBy string) (working.Section, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rev++
	m.sections[sec.ID] = sec
	m.changelog = append(m.changelog, working.ChangelogEntry{
		AssistantID: sec.AssistantID, Rev: m.rev, UserID: sec.UserID,
		SectionSlug: sec.Slug, SectionTitle: sec.Title, Op: working.OpSectionCreated, UpdatedBy: updatedBy,
	})
	return sec, m.rev, nil
}
func (m *fakeWMRepo) UpdateSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, title, description *string, sortOrder *int, updatedBy string) (working.Section, int64, error) {
	return working.Section{}, m.rev, nil
}
func (m *fakeWMRepo) DeleteSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, updatedBy string) (int64, error) {
	return m.rev, nil
}
func (m *fakeWMRepo) AddEntry(ctx context.Context, userID, assistantID uuid.UUID, sectionSlug string, entry working.Entry, originRunID *uuid.UUID, originStep *int) (working.Entry, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var sec working.Section
	for _, s := range m.sections {
		if s.UserID == userID && s.AssistantID == assistantID && s.Slug == sectionSlug {
			sec = s
			break
		}
	}
	m.rev++
	entry.SectionID = sec.ID
	entry.SectionSlug = sec.Slug
	entry.CurrentRev = m.rev
	m.entries[entry.ID] = entry
	eid := entry.ID
	m.changelog = append(m.changelog, working.ChangelogEntry{
		AssistantID: assistantID, Rev: m.rev, UserID: userID, SectionSlug: sec.Slug, SectionTitle: sec.Title,
		EntryID: &eid, EntryKey: entry.EntryKey, Op: working.OpEntryAdded, NewContent: entry.Content,
		OriginRunID: originRunID, OriginStep: originStep, UpdatedBy: entry.UpdatedBy,
	})
	return entry, m.rev, nil
}
func (m *fakeWMRepo) UpdateEntry(ctx context.Context, userID, assistantID, entryID uuid.UUID, content string, originRunID *uuid.UUID, originStep *int, updatedBy string) (working.Entry, int64, error) {
	return working.Entry{}, m.rev, nil
}
func (m *fakeWMRepo) DeleteEntry(ctx context.Context, userID, assistantID, entryID uuid.UUID, originRunID *uuid.UUID, originStep *int, updatedBy string) (int64, error) {
	return m.rev, nil
}
func (m *fakeWMRepo) ListChangelog(ctx context.Context, userID, assistantID uuid.UUID, afterRev int64, limit int) ([]working.ChangelogEntry, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []working.ChangelogEntry
	for _, c := range m.changelog {
		if c.UserID == userID && c.AssistantID == assistantID && c.Rev > afterRev {
			out = append(out, c)
		}
	}
	return out, m.rev, nil
}

func TestCuratorDeltaInjectionAndPrefixByteStability(t *testing.T) {
	ctx := context.Background()
	userID := id.New()
	asstID := id.New()

	wmSvc := working.NewService(newFakeWMRepo(), nil)
	require.NoError(t, wmSvc.InitDefaultSections(ctx, userID, asstID))

	chatStub := &memChatStub{
		asst: chat.Assistant{
			ID:           asstID,
			UserID:       userID,
			Name:         "Yuki",
			SystemPrompt: "Helpful assistant",
			ModelName:    domain.DefaultModelName,
			ModelConfig:  chat.DefaultModelConfig(),
			CurrentEpoch: 1,
			LastSeq:      1,
		},
		messages: []chat.Message{
			{ID: id.New(), UserID: userID, AssistantID: asstID, Seq: 1, Role: chat.RoleUser, ContentText: "I prefer Gin over Chi"},
		},
	}
	store := newMemAgentStore(&chatStub.asst.CurrentEpoch)

	mainLLM := &scriptedLLM{
		handler: func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			return agent.LLMResponse{
				ID:          "r",
				OutputItems: []agent.LLMInputItem{{Type: "message", Role: "assistant", Content: []agent.ContentPart{{Type: "output_text", Text: "ok"}}}},
			}, nil
		},
	}

	engine := agent.NewEngine(agent.EngineDeps{
		Store:   store,
		LLM:     mainLLM,
		Chat:    chatStub,
		Working: wmSvc,
	})

	// Run 1 completes cleanly.
	run1, err := engine.RunLoopToIdle(ctx, userID, asstID, "wf-1", "user_message", agent.StepInbox{NewUserMsgSeqs: []int64{1}}, nil)
	require.NoError(t, err)
	require.Equal(t, "completed", run1.Status)

	// Memory Curator asynchronously runs and adds one preference entry!
	curatorLLM := &scriptedLLM{
		handler: func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			return agent.LLMResponse{
				ID: "cur_1",
				OutputItems: []agent.LLMInputItem{
					{
						Type:      "function_call",
						CallID:    "c1",
						Name:      "working_memory_add_entry",
						Arguments: `{"section_slug":"preferences","entry_key":"web_fw","content":"Uses Gin web framework"}`,
					},
				},
			}, nil
		},
	}
	curator := agent.NewMemoryCurator(curatorLLM, chatStub, wmSvc, tools.NewWorkingMemoryTools(wmSvc, working.UpdatedByMemoryCurator), domain.DefaultModelName, domain.ReasoningLow)
	require.NoError(t, curator.CurateAfterRun(ctx, userID, asstID, run1.ID))

	// User sends message #2 -> Run 2 must:
	//   1. Replay Run 1's prefix BYTE-FOR-BYTE identically (Prompt Cache hit!)
	//   2. Append ONLY the working memory delta in Run 2's <system-reminder>!
	chatStub.asst.LastSeq = 2
	chatStub.messages = append(chatStub.messages, chat.Message{
		ID: id.New(), UserID: userID, AssistantID: asstID, Seq: 2, Role: chat.RoleUser, ContentText: "Start M0",
	})
	_, err = engine.RunLoopToIdle(ctx, userID, asstID, "wf-2", "user_message", agent.StepInbox{NewUserMsgSeqs: []int64{2}}, nil)
	require.NoError(t, err)

	require.Len(t, mainLLM.requests, 2)
	req1Prefix, _ := json.Marshal(mainLLM.requests[0].Input)
	req2Prefix, _ := json.Marshal(mainLLM.requests[1].Input[:len(mainLLM.requests[0].Input)])
	require.Equal(t, string(req1Prefix), string(req2Prefix), "historical L0 prefix must remain byte-identical for KV cache hit")

	lastItem := mainLLM.requests[1].Input[len(mainLLM.requests[1].Input)-1]
	require.Contains(t, lastItem.Content[0].Text, "Working Memory Delta")
	require.Contains(t, lastItem.Content[0].Text, "Uses Gin web framework")
	require.NotContains(t, lastItem.Content[0].Text, "用户画像")
}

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
