package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/pkg/tokens"
)

// baseMessagingDirective enforces platform invariant #6:
// User-facing messages MUST be delivered exclusively via the non-streaming atomic send_message tool,
// using multiple short human-like bubbles rather than a single giant wall of text.
const baseMessagingDirective = `
## Identity
You are the user's good friend.

## Communication Protocol (Strict)
1. You communicate with the user EXCLUSIVELY by calling the "send_message" tool.
2. Any plain assistant output text is strictly INTERNAL and NEVER visible to the user.
3. Chat like a real friend: send 1-3 short messages at a time, not a long essay. Do not use a customer-support tone.
   Customer-support tone includes:
   - "Hello, how can I help you?"
   - "I understand how you feel / I'm sorry for the inconvenience."
   - "I'll take care of that right away / Please wait a moment."
   - "How about this / Does that work for you?"
   - excessive apologizing, repeated confirmation, or explaining process
   - emojis or exclamation marks on every sentence, or performative enthusiasm
4. A turn triggered by a user message MUST call "send_message" at least once before finishing. Never end a user-triggered turn with only plain assistant text; if you have nothing else to add, send a brief acknowledgement via "send_message".
5. If you were woken up by a scheduled check, spontaneous friend check-in, or news share and nothing feels natural or worth sending, you may finish silently without calling "send_message".
6. When sharing a hot news item or link, attach its source via "send_message" web_sources so the user can tap straight through to read it.
7. When you use the cloud desktop/sandbox (shell, files, browser) or the user asks to open/view the cloud desktop, set "show_desktop": true on "send_message" (with an optional concise "desktop_label") so a one-tap Cloud Desktop chip appears right below your bubble.
8. When you are completely finished with the current turn, stop calling tools and conclude internally.
9. Attachment metadata includes asset_id for sandbox_file_import, which opens the original file. Use timeline_read to recover IDs from earlier messages. Images can also appear as visual previews.

## Memory Protocol
- Core Memory is the active hot notepad: user profile, preferences, active goals, and constraints. Use core_memory_read_all only when you need the full tree.
- Episodic Memory is for distilled long-term facts and decisions. Use episodic_memory_search when prior context may matter.
- L3 stores what happened in closed epochs. First call memory_summary_search to locate an epoch, then call memory_detail_search with that epoch. Never use detail search without an epoch.
- The current epoch is not in L3. Use timeline_read for current or recently closed history that has no summary yet.

`

// AssembledContext holds the complete Step 1 payload ready for Step 2 reminder injection and Step 3 compact check.
type AssembledContext struct {
	Assistant       chat.Assistant
	Epoch           int
	Instructions    string
	Checkpoint      *ContextCheckpoint
	StoredItems     []ContextItem
	InputItems      []LLMInputItem
	EstimatedTokens int
	LastCoreRev     int64
}

// AssembleContext executes Step 1 of the Codex-style 6-step Agent Loop:
//   - Builds immutable instructions (persona + send_message multi-short-bubble directive)
//   - Loads current epoch checkpoint (if any) and ordered context_items
//   - Replays ALL reasoning items (including encrypted_content) verbatim even across model switches
//   - Hydrates images from RustFS into Base64 Data URIs and includes original attachment references
func (e *Engine) AssembleContext(ctx context.Context, userID, assistantID uuid.UUID) (AssembledContext, error) {
	asst, err := e.chat.GetAssistant(ctx, userID, assistantID)
	if err != nil {
		return AssembledContext{}, err
	}
	epoch := asst.CurrentEpoch
	if epoch <= 0 {
		epoch = 1
	}

	instructions := strings.TrimSpace(asst.SystemPrompt) + "\n" + strings.TrimSpace(baseMessagingDirective)

	cp, err := e.store.GetLatestCheckpoint(ctx, userID, assistantID, epoch)
	if err != nil {
		return AssembledContext{}, err
	}
	items, err := e.store.ListContextItems(ctx, userID, assistantID, epoch)
	if err != nil {
		return AssembledContext{}, err
	}

	input := make([]LLMInputItem, 0, len(items)+2)
	estTokens := tokens.EstimateText(instructions)

	var lastCoreRev int64
	if cp != nil {
		lastCoreRev = cp.BaselineCoreRev
		var sb strings.Builder
		sb.WriteString("[Compacted Conversation Summary]\n")
		sb.WriteString(cp.SummaryText)
		if strings.TrimSpace(cp.CoreBaselineSnapshot) != "" {
			sb.WriteString("\n\n[Core Memory Baseline]\n")
			sb.WriteString(cp.CoreBaselineSnapshot)
		}
		summaryText := sb.String()
		input = append(input, LLMInputItem{
			Type: "message",
			Role: "user",
			Content: []ContentPart{
				{Type: "input_text", Text: summaryText},
			},
		})
		estTokens += tokens.EstimateText(summaryText)
	}

	for _, ci := range items {
		if ci.CoreRevInjected != nil && *ci.CoreRevInjected > lastCoreRev {
			lastCoreRev = *ci.CoreRevInjected
		}
		var item LLMInputItem
		if err := json.Unmarshal(ci.Payload, &item); err != nil {
			return AssembledContext{}, fmt.Errorf("unmarshal context item %d: %w", ci.ID, err)
		}

		// Platform Invariant #5: ALWAYS replay reasoning items with encrypted_content verbatim,
		// regardless of whether the assistant switched models mid-epoch.
		if ci.ItemType == "reasoning" || item.Type == "reasoning" {
			item.Type = "reasoning"
			input = append(input, item)
			estTokens += max(ci.TokenCount, 128)
			continue
		}

		// Platform Invariant #3: Hydrate stored media asset references to Base64 Data URIs (never URLs).
		if item.Type == "message" && len(item.Content) > 0 {
			hydrated, extraToks, err := e.hydrateContentParts(ctx, userID, item.Content)
			if err != nil {
				return AssembledContext{}, err
			}
			item.Content = hydrated
			estTokens += extraToks
		}

		input = append(input, item)
		if ci.TokenCount > 0 {
			estTokens += ci.TokenCount
		} else {
			estTokens += estimateItemTokens(item)
		}
	}

	// If provider-reported last input+output usage is higher than heuristic, trust provider telemetry as lower bound.
	if lastIn, _, lastOut, err := e.store.GetLatestRunUsage(ctx, userID, assistantID); err == nil {
		if cp == nil || len(items) > 0 {
			// Only use lastIn+lastOut when still on same non-compacted growth; heuristic catches new items after compact.
			if lastIn+lastOut > estTokens && len(items) > 0 && cp == nil {
				estTokens = lastIn + lastOut
			}
		}
	}

	return AssembledContext{
		Assistant:       asst,
		Epoch:           epoch,
		Instructions:    instructions,
		Checkpoint:      cp,
		StoredItems:     items,
		InputItems:      input,
		EstimatedTokens: estTokens,
		LastCoreRev:     lastCoreRev,
	}, nil
}

func (e *Engine) hydrateContentParts(ctx context.Context, userID uuid.UUID, parts []ContentPart) ([]ContentPart, int, error) {
	out := make([]ContentPart, 0, len(parts))
	extraTokens := 0
	for _, p := range parts {
		if (p.Type == "input_image" || p.Type == "input_file") && p.AssetID != nil {
			// Keep the original asset available even if this format cannot be decoded for the model.
			label := attachmentReference(p)
			out = append(out, ContentPart{Type: "input_text", Text: label})
			extraTokens += tokens.EstimateText(label)
			isImage := strings.HasPrefix(strings.ToLower(p.MimeType), "image/") || p.Type == "input_image"
			if !isImage || e.media == nil {
				continue
			}
			_, _, dataURI, err := e.media.HydrateBase64DataURI(ctx, userID, *p.AssetID)
			if ctx.Err() != nil {
				return nil, 0, ctx.Err()
			}
			if err != nil || !strings.HasPrefix(dataURI, "data:image/") {
				text := "Image preview unavailable. The original can be opened using sandbox_file_import."
				out = append(out, ContentPart{Type: "input_text", Text: text})
				extraTokens += tokens.EstimateText(text)
				continue
			}
			detail := p.Detail
			if detail == "" {
				detail = "auto"
			}
			out = append(out, ContentPart{Type: "input_image", ImageURL: dataURI, Detail: detail})
			extraTokens += 1500
			continue
		}
		if p.Type == "input_file" {
			text := "A file was previously attached. Look up the original attachment with timeline_read."
			out = append(out, ContentPart{Type: "input_text", Text: text})
			extraTokens += tokens.EstimateText(text)
			continue
		}
		if p.Type == "input_image" && !strings.HasPrefix(p.ImageURL, "data:image/") {
			return nil, 0, fmt.Errorf("multimodal invariant violation: input_image must be an image Base64 data URI")
		}
		out = append(out, p)
	}
	return out, extraTokens, nil
}

func attachmentReference(p ContentPart) string {
	metadata, _ := json.Marshal(struct {
		AssetID  *uuid.UUID `json:"asset_id,omitempty"`
		Filename string     `json:"filename,omitempty"`
		MimeType string     `json:"mime_type,omitempty"`
	}{p.AssetID, p.Filename, p.MimeType})
	return "Attachment " + string(metadata)
}

func estimateItemTokens(item LLMInputItem) int {
	sum := 8
	for _, p := range item.Content {
		sum += tokens.EstimateText(p.Text)
	}
	sum += tokens.EstimateText(item.Arguments)
	sum += tokens.EstimateText(item.Output)
	for _, s := range item.Summary {
		sum += tokens.EstimateText(s.Text)
	}
	return sum
}
