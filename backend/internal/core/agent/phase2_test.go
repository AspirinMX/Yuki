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
	"github.com/AspirinMX/yuki/internal/core/agent/tools"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/working"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
	"github.com/AspirinMX/yuki/pkg/id"
)

type stubAssetReader struct {
	assets map[uuid.UUID]media.Asset
}

func (s *stubAssetReader) GetAsset(_ context.Context, userID, assetID uuid.UUID) (media.Asset, error) {
	a, ok := s.assets[assetID]
	if !ok || a.UserID != userID {
		return media.Asset{}, domain.ErrNotFound
	}
	return a, nil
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

type stubSandboxSvc struct {
	execCalls atomic.Int32
}

func (s *stubSandboxSvc) OpenShell(_ context.Context, _, _ uuid.UUID, _ string, _ map[string]string) (sandbox.ShellOpenResult, error) {
	return sandbox.ShellOpenResult{SessionID: "sh_1", Cwd: "/workspace", State: "idle"}, nil
}
func (s *stubSandboxSvc) ExecShell(_ context.Context, _, _ uuid.UUID, in sandbox.ShellExecInput) (sandbox.ShellExecResult, error) {
	s.execCalls.Add(1)
	ec := 0
	return sandbox.ShellExecResult{SessionID: "sh_1", ExecID: "ex_1", Status: "completed", ExitCode: &ec, Cwd: "/workspace", Output: "ok: " + in.Command}, nil
}
func (s *stubSandboxSvc) PollShell(_ context.Context, _, _ uuid.UUID, sid string, _ int64, _ int) (sandbox.ShellPollResult, error) {
	return sandbox.ShellPollResult{SessionID: sid, Status: "completed", EOF: true}, nil
}
func (s *stubSandboxSvc) InteractShell(_ context.Context, _, _ uuid.UUID, _, _, _ string, _ bool) error {
	return nil
}
func (s *stubSandboxSvc) ReadFile(_ context.Context, _, _ uuid.UUID, path string, _, _ int) (sandbox.FileReadResult, error) {
	return sandbox.FileReadResult{Path: path, Content: "data"}, nil
}
func (s *stubSandboxSvc) ListFiles(_ context.Context, _, _ uuid.UUID, _, _ string) (sandbox.FileListResult, error) {
	return sandbox.FileListResult{}, nil
}
func (s *stubSandboxSvc) WriteFile(_ context.Context, _, _ uuid.UUID, path, _ string) (sandbox.FileWriteResult, error) {
	return sandbox.FileWriteResult{Path: path, SHA256: "abc"}, nil
}
func (s *stubSandboxSvc) EditFile(_ context.Context, _, _ uuid.UUID, path string, edits []sandbox.TextEdit, _ string) (sandbox.FileEditResult, error) {
	return sandbox.FileEditResult{Path: path, EditsApplied: len(edits)}, nil
}
func (s *stubSandboxSvc) ImportAssetToSandbox(_ context.Context, _, _, aid uuid.UUID, target string) (sandbox.FileImportResult, error) {
	return sandbox.FileImportResult{AssetID: aid, Path: target}, nil
}
func (s *stubSandboxSvc) ExportFileFromSandbox(_ context.Context, _, _ uuid.UUID, src, fn string) (sandbox.FileExportResult, error) {
	return sandbox.FileExportResult{AssetID: id.New(), Filename: fn, SourcePath: src}, nil
}

func TestMediaInspectHydratesImageToBase64OnNextStepAndRejectsAudio(t *testing.T) {
	ctx := context.Background()
	userID := id.New()
	asstID := id.New()
	imageID := id.New()
	audioID := id.New()

	hydrator := &fakeHydrator{
		assets: map[uuid.UUID]struct {
			mime     string
			filename string
			dataURI  string
		}{
			imageID: {mime: "image/png", filename: "chart.png", dataURI: "data:image/png;base64,iVBORw0KGgo="},
		},
	}
	reader := &stubAssetReader{
		assets: map[uuid.UUID]media.Asset{
			imageID: {ID: imageID, UserID: userID, MimeType: "image/png", Filename: "chart.png", UploadStatus: media.UploadStatusUploaded},
			audioID: {ID: audioID, UserID: userID, MimeType: "audio/mpeg", Filename: "voice.mp3", UploadStatus: media.UploadStatusUploaded},
		},
	}

	chatStub := &memChatStub{
		asst: chat.Assistant{
			ID:           asstID,
			UserID:       userID,
			Name:         "Yuki",
			SystemPrompt: "Helper",
			ModelName:    domain.DefaultModelName,
			ModelConfig:  chat.DefaultModelConfig(),
			CurrentEpoch: 1,
			LastSeq:      1,
		},
		messages: []chat.Message{
			{ID: id.New(), UserID: userID, AssistantID: asstID, Seq: 1, Role: chat.RoleUser, ContentText: "Inspect the chart"},
		},
	}
	store := newMemAgentStore(&chatStub.asst.CurrentEpoch)
	sbx := &stubSandboxSvc{}

	var step2SawBase64Image bool
	var step2SawAudioRejected bool
	llm := &scriptedLLM{
		handler: func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			if callIdx == 0 {
				fc1 := agent.LLMInputItem{
					Type:      "function_call",
					CallID:    "call_image",
					Name:      "media_inspect",
					Arguments: `{"asset_id":"` + imageID.String() + `"}`,
				}
				fc2 := agent.LLMInputItem{
					Type:      "function_call",
					CallID:    "call_audio",
					Name:      "media_inspect",
					Arguments: `{"asset_id":"` + audioID.String() + `"}`,
				}
				fc3 := agent.LLMInputItem{
					Type:      "function_call",
					CallID:    "call_sbx",
					Name:      "sandbox_shell_exec",
					Arguments: `{"command":"python3 -c 'print(42)'"}`,
				}
				if onItemDone != nil {
					onItemDone(fc1)
					onItemDone(fc2)
					onItemDone(fc3)
				}
				return agent.LLMResponse{ID: "r1", OutputItems: []agent.LLMInputItem{fc1, fc2, fc3}}, nil
			}
			// Step 2: verify image was hydrated into Base64 input_image (never URL) and audio was cleanly rejected.
			for _, it := range req.Input {
				if it.Type == "function_call_output" && it.CallID == "call_audio" && strings.Contains(it.Output, "only images") {
					step2SawAudioRejected = true
				}
				if it.Type == "message" && it.Role == "user" {
					for _, p := range it.Content {
						if p.Type == "input_image" && p.ImageURL == "data:image/png;base64,iVBORw0KGgo=" {
							step2SawBase64Image = true
						}
					}
				}
			}
			return agent.LLMResponse{
				ID:          "r2",
				OutputItems: []agent.LLMInputItem{{Type: "message", Role: "assistant", Content: []agent.ContentPart{{Type: "output_text", Text: "done"}}}},
			}, nil
		},
	}

	allTools := append([]agent.Tool{}, tools.NewPhase2MemoryTools(nil, nil, reader)...)
	allTools = append(allTools, tools.NewSandboxTools(sbx)...)

	engine := agent.NewEngine(agent.EngineDeps{
		Store: store,
		LLM:   llm,
		Chat:  chatStub,
		Media: hydrator,
		Tools: allTools,
	})

	run, err := engine.RunLoopToIdle(ctx, userID, asstID, "wf-p2", "user_message", agent.StepInbox{NewUserMsgSeqs: []int64{1}}, nil)
	require.NoError(t, err)
	require.Equal(t, "completed", run.Status)
	require.True(t, step2SawBase64Image, "media_inspect must hydrate image to Base64 Data URI on next Step 1")
	require.True(t, step2SawAudioRejected, "media_inspect must reject unsupported audio MIME")
	require.Equal(t, int32(1), sbx.execCalls.Load())
	// Confirm persisted context_items never stored raw Base64 payload for the inspected image.
	for _, ci := range store.items {
		require.NotContains(t, string(ci.Payload), "iVBORw0KGgo=")
	}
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
	wmSvc := working.NewService(newFakeWMRepo(), nil)
	require.NoError(t, wmSvc.InitDefaultSections(ctx, userID, asstID))
	curator := agent.NewMemoryCurator(curatorLLM, chatStub, wmSvc, nil, domain.DefaultModelName, domain.ReasoningLow).
		WithPhase2Memory(epStub, arStub, tools.NewEpisodicCuratorTools(epStub)...)

	require.NoError(t, curator.CurateAfterRun(ctx, userID, asstID, id.New()))
	require.True(t, curatorPromptSawTags)
	require.True(t, curatorPromptSawCandidate)
	require.Equal(t, int32(2), arStub.archivedCalls.Load())
	require.Len(t, epStub.recorded, 1)
	require.Equal(t, &oldMemID, epStub.recorded[0].SupersedesID)
}
