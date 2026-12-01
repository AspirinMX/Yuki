package app

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/dot/internal/core/agent"
	"github.com/AspirinMX/dot/internal/core/chat"
	"github.com/AspirinMX/dot/internal/core/domain"
	"github.com/AspirinMX/dot/internal/core/memory/search"
)

// chatTimelineBridge adapts core/chat.Service to core/memory/archive.TimelineReader in the app wiring layer.
type chatTimelineBridge struct {
	chat *chat.Service
}

func (b chatTimelineBridge) ListTimelineTurns(ctx context.Context, userID, assistantID uuid.UUID, fromSeq, toSeq int64, limit int) ([]search.TimelineTurn, error) {
	msgs, err := b.chat.ListMessagesRange(ctx, userID, assistantID, fromSeq, toSeq, limit)
	if err != nil {
		return nil, err
	}
	turns := make([]search.TimelineTurn, 0, len(msgs))
	for _, m := range msgs {
		turns = append(turns, search.TimelineTurn{
			Seq:       m.Seq,
			Role:      m.Role,
			Content:   m.ContentText,
			CreatedAt: m.CreatedAt,
		})
	}
	return turns, nil
}

// visualLLMBridge adapts agent.LLMClient (backed by official openai-go/v3) to archive.VisualLLMCaller
// for unified Image + PDF Base64 extraction into L3 archive.
type visualLLMBridge struct {
	llm agent.LLMClient
}

func (b visualLLMBridge) ExtractFromDataURI(ctx context.Context, model string, effort domain.ReasoningEffort, mimeType, filename, dataURI, prompt string) (string, error) {
	var mediaPart agent.ContentPart
	if strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		mediaPart = agent.ContentPart{
			Type:     "input_image",
			ImageURL: dataURI,
			Detail:   "high",
		}
	} else {
		mediaPart = agent.ContentPart{
			Type:     "input_file",
			FileData: dataURI,
			Filename: filename,
		}
	}

	resp, err := b.llm.StreamResponse(ctx, agent.LLMRequest{
		Model: model,
		Input: []agent.LLMInputItem{
			{
				Type: "message",
				Role: "user",
				Content: []agent.ContentPart{
					{Type: "input_text", Text: prompt},
					mediaPart,
				},
			},
		},
		MaxOutputTokens:   4096,
		ReasoningEffort:   effort,
		ParallelToolCalls: false,
	}, nil, nil)
	if err != nil {
		return "", err
	}

	var out []string
	for _, it := range resp.OutputItems {
		if it.Type == "message" && it.Role == "assistant" {
			for _, p := range it.Content {
				if (p.Type == "output_text" || p.Type == "input_text") && strings.TrimSpace(p.Text) != "" {
					out = append(out, p.Text)
				}
			}
		}
	}
	return strings.Join(out, "\n"), nil
}
