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
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/core"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/pkg/id"
)

type fakeCoreRepo struct {
	mu        sync.Mutex
	rev       int64
	sections  map[uuid.UUID]core.Section
	entries   map[uuid.UUID]core.Entry
	changelog []core.ChangelogEntry
}

func newFakeCoreRepo() *fakeCoreRepo {
	return &fakeCoreRepo{
		sections: make(map[uuid.UUID]core.Section),
		entries:  make(map[uuid.UUID]core.Entry),
	}
}
func (m *fakeCoreRepo) GetTree(ctx context.Context, userID, assistantID uuid.UUID) (core.Tree, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var secs []core.Section
	for _, s := range m.sections {
		if s.UserID == userID && s.AssistantID == assistantID {
			cp := s
			for _, e := range m.entries {
				if e.SectionID == s.ID {
					cp.Entries = append(cp.Entries, e)
				}
			}
			secs = append(secs, cp)
		}
	}
	return core.Tree{AssistantID: assistantID, LatestRev: m.rev, Sections: secs}, nil
}
func (m *fakeCoreRepo) CreateSection(ctx context.Context, sec core.Section, originRunID *uuid.UUID, originStep *int, updatedBy string) (core.Section, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rev++
	m.sections[sec.ID] = sec
	m.changelog = append(m.changelog, core.ChangelogEntry{
		AssistantID: sec.AssistantID, Rev: m.rev, UserID: sec.UserID,
		SectionSlug: sec.Slug, SectionTitle: sec.Title, Op: core.OpSectionCreated, UpdatedBy: updatedBy,
	})
	return sec, m.rev, nil
}
func (m *fakeCoreRepo) UpdateSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, title, description *string, sortOrder *int, updatedBy string) (core.Section, int64, error) {
	return core.Section{}, m.rev, nil
}
func (m *fakeCoreRepo) DeleteSection(ctx context.Context, userID, assistantID, sectionID uuid.UUID, updatedBy string) (int64, error) {
	return m.rev, nil
}
func (m *fakeCoreRepo) AddEntry(ctx context.Context, userID, assistantID uuid.UUID, sectionSlug string, entry core.Entry, originRunID *uuid.UUID, originStep *int) (core.Entry, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var sec core.Section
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
	m.changelog = append(m.changelog, core.ChangelogEntry{
		AssistantID: assistantID, Rev: m.rev, UserID: userID, SectionSlug: sec.Slug, SectionTitle: sec.Title,
		EntryID: &eid, EntryKey: entry.EntryKey, Op: core.OpEntryAdded, NewContent: entry.Content,
		OriginRunID: originRunID, OriginStep: originStep, UpdatedBy: entry.UpdatedBy,
	})
	return entry, m.rev, nil
}
func (m *fakeCoreRepo) UpdateEntry(ctx context.Context, userID, assistantID, entryID uuid.UUID, content string, originRunID *uuid.UUID, originStep *int, updatedBy string) (core.Entry, int64, error) {
	return core.Entry{}, m.rev, nil
}
func (m *fakeCoreRepo) DeleteEntry(ctx context.Context, userID, assistantID, entryID uuid.UUID, originRunID *uuid.UUID, originStep *int, updatedBy string) (int64, error) {
	return m.rev, nil
}
func (m *fakeCoreRepo) ListChangelog(ctx context.Context, userID, assistantID uuid.UUID, afterRev int64, limit int) ([]core.ChangelogEntry, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []core.ChangelogEntry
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

	cmSvc := core.NewService(newFakeCoreRepo(), nil)
	require.NoError(t, cmSvc.InitDefaultSections(ctx, userID, asstID))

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
		Store: store,
		LLM:   mainLLM,
		Chat:  chatStub,
		Core:  cmSvc,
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
						Name:      "core_memory_add_entry",
						Arguments: `{"section_slug":"preferences","entry_key":"web_fw","content":"Uses Gin web framework"}`,
					},
				},
			}, nil
		},
	}
	curator := agent.NewMemoryCurator(curatorLLM, chatStub, cmSvc, tools.NewCoreMemoryTools(cmSvc, core.UpdatedByMemoryCurator), domain.DefaultModelName, domain.ReasoningLow)
	require.NoError(t, curator.CurateAfterRun(ctx, userID, asstID, run1.ID))

	// User sends message #2 -> Run 2 must:
	//   1. Replay Run 1's prefix BYTE-FOR-BYTE identically (Prompt Cache hit!)
	//   2. Append ONLY the Core Memory delta in Run 2's <system-reminder>!
	chatStub.asst.LastSeq = 2
	chatStub.messages = append(chatStub.messages, chat.Message{
		ID: id.New(), UserID: userID, AssistantID: asstID, Seq: 2, Role: chat.RoleUser, ContentText: "What web framework do I prefer?",
	})
	_, err = engine.RunLoopToIdle(ctx, userID, asstID, "wf-2", "user_message", agent.StepInbox{NewUserMsgSeqs: []int64{2}}, nil)
	require.NoError(t, err)

	require.Len(t, mainLLM.requests, 2)
	req1Prefix, _ := json.Marshal(mainLLM.requests[0].Input)
	req2Prefix, _ := json.Marshal(mainLLM.requests[1].Input[:len(mainLLM.requests[0].Input)])
	require.Equal(t, string(req1Prefix), string(req2Prefix), "historical L0 prefix must remain byte-identical for KV cache hit")

	lastItem := mainLLM.requests[1].Input[len(mainLLM.requests[1].Input)-1]
	require.Contains(t, lastItem.Content[0].Text, "Core Memory Delta")
	require.Contains(t, lastItem.Content[0].Text, "Uses Gin web framework")
	require.NotContains(t, lastItem.Content[0].Text, "用户画像")
}

type stubArchiveSvc struct {
	archivedCalls atomic.Int32
	lastUpToSeq   int64
}

func (s *stubArchiveSvc) IngestTextDocument(_ context.Context, in archive.IngestTextInput) (archive.Document, error) {
	return archive.Document{ID: id.New(), Title: in.Title, SourceType: in.SourceType}, nil
}

func (s *stubArchiveSvc) ArchiveTimelineRange(_ context.Context, _, _ uuid.UUID, upToSeq int64, _ int64) (int, error) {
	s.archivedCalls.Add(1)
	s.lastUpToSeq = upToSeq
	return 1, nil
}

func (s *stubArchiveSvc) Search(_ context.Context, _ archive.SearchInput) ([]archive.SearchHit, error) {
	return nil, nil
}

type stubEpisodicSvc struct {
	recorded []episodic.RecordInput
	topTags  []episodic.TagCount
	hits     []episodic.SearchHit
}

func (s *stubEpisodicSvc) Record(_ context.Context, in episodic.RecordInput) (episodic.Memory, error) {
	s.recorded = append(s.recorded, in)
	return episodic.Memory{ID: id.New(), UserID: in.UserID, AssistantID: in.AssistantID, Content: in.Content, Tags: in.Tags}, nil
}

func (s *stubEpisodicSvc) Update(_ context.Context, in episodic.UpdateInput) (episodic.Memory, error) {
	return episodic.Memory{ID: in.MemoryID}, nil
}

func (s *stubEpisodicSvc) Search(_ context.Context, _ episodic.SearchInput) ([]episodic.SearchHit, error) {
	return s.hits, nil
}

func (s *stubEpisodicSvc) ListTopTags(_ context.Context, _, _ uuid.UUID, _ int) ([]episodic.TagCount, error) {
	return s.topTags, nil
}

func TestCompactFlushesArchiveAndCuratorUsesTopTagsAndSupersedes(t *testing.T) {
	ctx := context.Background()
	userID := id.New()
	asstID := id.New()
	oldMemID := id.New()

	chatStub := &memChatStub{
		asst: chat.Assistant{
			ID:           asstID,
			UserID:       userID,
			Name:         "Yuki",
			SystemPrompt: "Helper",
			ModelName:    domain.DefaultModelName,
			ModelConfig:  chat.DefaultModelConfig(),
			CurrentEpoch: 1,
			LastSeq:      6,
		},
		messages: []chat.Message{
			{ID: id.New(), UserID: userID, AssistantID: asstID, Seq: 5, Role: chat.RoleUser, ContentText: "Switch to Gin from Fiber"},
			{ID: id.New(), UserID: userID, AssistantID: asstID, Seq: 6, Role: chat.RoleAssistant, ContentText: "Noted, using Gin now."},
		},
	}
	store := newMemAgentStore(&chatStub.asst.CurrentEpoch)
	arStub := &stubArchiveSvc{}
	epStub := &stubEpisodicSvc{
		topTags: []episodic.TagCount{{Tag: "golang", Count: 12}, {Tag: "偏好", Count: 7}},
		hits: []episodic.SearchHit{
			{Memory: episodic.Memory{ID: oldMemID, Content: "Uses Fiber", Tags: []string{"golang", "偏好"}}},
		},
	}

	// 1. CompactContext flushes unarchived timeline into L3 archive first.
	compactLLM := &scriptedLLM{
		handler: func(_ int, _ agent.LLMRequest, _ func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			return agent.LLMResponse{
				ID:          "cmp_1",
				OutputItems: []agent.LLMInputItem{{Type: "message", Role: "assistant", Content: []agent.ContentPart{{Type: "output_text", Text: "compacted summary"}}}},
			}, nil
		},
	}
	engine := agent.NewEngine(agent.EngineDeps{
		Store:   store,
		LLM:     compactLLM,
		Chat:    chatStub,
		Archive: arStub,
	})
	_, err := engine.CompactNow(ctx, userID, asstID)
	require.NoError(t, err)
	require.Equal(t, int32(1), arStub.archivedCalls.Load())
	require.Equal(t, int64(6), arStub.lastUpToSeq)

	// 2. Unified Curator receives Top-30 tags & similar active L2 memories and records supersede.
	var curatorPromptSawTags, curatorPromptSawCandidate bool
	curatorLLM := &scriptedLLM{
		handler: func(_ int, req agent.LLMRequest, _ func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			promptText := req.Input[0].Content[0].Text
			curatorPromptSawTags = strings.Contains(promptText, "golang(12)")
			curatorPromptSawCandidate = strings.Contains(promptText, oldMemID.String())
			args, _ := json.Marshal(map[string]any{
				"content":       "Switched from Fiber to Gin for Go backend",
				"tags":          []string{"golang", "偏好"},
				"supersedes_id": oldMemID.String(),
			})
			return agent.LLMResponse{
				ID: "cur_1",
				OutputItems: []agent.LLMInputItem{
					{Type: "function_call", CallID: "c1", Name: "episodic_memory_record", Arguments: string(args)},
				},
			}, nil
		},
	}
	cmSvc := core.NewService(newFakeCoreRepo(), nil)
	require.NoError(t, cmSvc.InitDefaultSections(ctx, userID, asstID))
	curator := agent.NewMemoryCurator(curatorLLM, chatStub, cmSvc, nil, domain.DefaultModelName, domain.ReasoningLow).
		WithLongTermMemory(epStub, arStub, tools.NewEpisodicCuratorTools(epStub)...)

	require.NoError(t, curator.CurateAfterRun(ctx, userID, asstID, id.New()))
	require.True(t, curatorPromptSawTags)
	require.True(t, curatorPromptSawCandidate)
	require.Equal(t, int32(2), arStub.archivedCalls.Load())
	require.Len(t, epStub.recorded, 1)
	require.Equal(t, &oldMemID, epStub.recorded[0].SupersedesID)
}
