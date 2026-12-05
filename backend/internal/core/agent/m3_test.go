package agent_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/agent/tools"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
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

	run, err := engine.RunLoopToIdle(ctx, userID, asstID, "wf-mm", "user_message", agent.StepInbox{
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
