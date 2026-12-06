package agent_test

import (
	"context"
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
	"github.com/AspirinMX/yuki/internal/core/sandbox"
	"github.com/AspirinMX/yuki/pkg/id"
)

type fakeHydrator struct {
	assets map[uuid.UUID]struct {
		mime     string
		filename string
		dataURI  string
	}
}

func (f *fakeHydrator) HydrateBase64DataURI(ctx context.Context, userID, assetID uuid.UUID) (string, string, string, error) {
	a, ok := f.assets[assetID]
	if !ok {
		return "", "", "", domain.ErrNotFound
	}
	return a.mime, a.filename, a.dataURI, nil
}

func TestUserAttachmentsProvideOriginalIDsAndOnlyImagesReachModel(t *testing.T) {
	ctx := context.Background()
	userID := id.New()
	asstID := id.New()
	imgAssetID := id.New()
	pdfAssetID := id.New()

	hydrator := &fakeHydrator{
		assets: map[uuid.UUID]struct {
			mime     string
			filename string
			dataURI  string
		}{
			imgAssetID: {mime: "image/png", filename: "err.png", dataURI: "data:image/png;base64,iVBORw0KGgo="},
			pdfAssetID: {mime: "application/pdf", filename: "spec.pdf", dataURI: "data:application/pdf;base64,JVBERi0xLjQ="},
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
			{
				ID:          id.New(),
				UserID:      userID,
				AssistantID: asstID,
				Seq:         1,
				Role:        chat.RoleUser,
				ContentText: "Check screenshot and PDF",
				Parts: []chat.MessagePart{
					{Type: "text", Text: "Check screenshot and PDF"},
					{Type: "image", AssetID: &imgAssetID, MimeType: "image/png", Filename: "err.png"},
					{Type: "file", AssetID: &pdfAssetID, MimeType: "application/pdf", Filename: "spec.pdf"},
				},
			},
		},
	}
	store := newMemAgentStore(&chatStub.asst.CurrentEpoch)

	var seenImageURI string
	var seenRefs []string
	llm := &scriptedLLM{
		handler: func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			for _, it := range req.Input {
				if it.Type == "message" && it.Role == "user" {
					for _, p := range it.Content {
						if p.Type == "input_image" {
							seenImageURI = p.ImageURL
						}
						if p.Type == "input_text" && strings.HasPrefix(p.Text, "Attachment ") {
							seenRefs = append(seenRefs, p.Text)
						}
						if p.Type == "input_file" {
							t.Errorf("unexpected binary file input: %s", p.Filename)
						}
					}
				}
			}
			return agent.LLMResponse{
				ID:          "resp_mm",
				OutputItems: []agent.LLMInputItem{{Type: "message", Role: "assistant", Content: []agent.ContentPart{{Type: "output_text", Text: "ok"}}}},
			}, nil
		},
	}

	engine := agent.NewEngine(agent.EngineDeps{
		Store: store,
		LLM:   llm,
		Chat:  chatStub,
		Media: hydrator,
	})

	run, err := engine.RunLoopToIdle(ctx, userID, asstID, "wf-attachments", "user_message", agent.StepInbox{
		NewUserMsgSeqs: []int64{1},
	}, nil)
	require.NoError(t, err)
	require.Equal(t, "completed", run.Status)

	// Verify OpenAI received strict Base64 Data URIs (never URLs!).
	require.Equal(t, "data:image/png;base64,iVBORw0KGgo=", seenImageURI)
	require.Contains(t, strings.Join(seenRefs, "\n"), imgAssetID.String())
	require.Contains(t, strings.Join(seenRefs, "\n"), pdfAssetID.String())
	require.Contains(t, strings.Join(seenRefs, "\n"), "spec.pdf")

	history, err := tools.NewTimelineReadTool(chatStub).Execute(ctx,
		agent.ToolExecContext{UserID: userID, AssistantID: asstID}, []byte(`{"from_seq":1,"to_seq":1}`))
	require.NoError(t, err)
	require.Contains(t, history.Output, imgAssetID.String())
	require.Contains(t, history.Output, pdfAssetID.String())

	// Verify PostgreSQL context_items kept ONLY lightweight asset_id refs (not giant Base64 payloads!).
	require.NotEmpty(t, store.items)
	userCtxPayload := string(store.items[0].Payload)
	require.Contains(t, userCtxPayload, imgAssetID.String())
	require.False(t, strings.Contains(userCtxPayload, "iVBORw0KGgo="))
}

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

	allTools := append([]agent.Tool{}, tools.NewMemoryAndMediaTools(nil, nil, reader)...)
	allTools = append(allTools, tools.NewSandboxTools(sbx)...)

	engine := agent.NewEngine(agent.EngineDeps{
		Store: store,
		LLM:   llm,
		Chat:  chatStub,
		Media: hydrator,
		Tools: allTools,
	})

	run, err := engine.RunLoopToIdle(ctx, userID, asstID, "wf-media-inspect", "user_message", agent.StepInbox{NewUserMsgSeqs: []int64{1}}, nil)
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
