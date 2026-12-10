package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/pkg/id"
)

// SendMessageTool is the ONLY channel for delivering user-visible messages (Platform Invariant #6).
// It executes atomically and non-streaming upon output_item.done so failed calls never leave half-typed bubbles.
type SendMessageTool struct {
	chat     agent.ChatService
	media    agent.MediaAssetReader
	userMeta agent.UserMetaReader
	realtime agent.RealtimeBus
	push     agent.PushNotifier
}

// NewSendMessageTool constructs the atomic send_message tool.
func NewSendMessageTool(chatSvc agent.ChatService, userMeta agent.UserMetaReader, rt agent.RealtimeBus, push agent.PushNotifier, mediaReader agent.MediaAssetReader) *SendMessageTool {
	return &SendMessageTool{
		chat:     chatSvc,
		media:    mediaReader,
		userMeta: userMeta,
		realtime: rt,
		push:     push,
	}
}

func (t *SendMessageTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "send_message",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description: "Send a complete, concise message bubble to the user in the Telegram-style chat. " +
			"Prefer sending multiple short, natural human-like messages over one huge block of text.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"content": {
					"type": "string",
					"description": "Message text in Markdown (concise, natural conversational bubble)."
				},
				"reply_to_seq": {
					"type": "integer",
					"description": "Optional timeline sequence number to quote/reply to."
				},
				"attachment_ids": {
					"type": "array",
					"items": {"type": "string"},
					"description": "Optional list of media_asset UUIDs to attach to this message."
				},
				"web_sources": {
					"type": "array",
					"description": "Optional list of up to 4 clickable web article links to display as compact source chips below the bubble.",
					"items": {
						"type": "object",
						"properties": {
							"title": {"type": "string", "description": "Concise source or article title"},
							"url": {"type": "string", "description": "Valid http:// or https:// URL"}
						},
						"required": ["url"],
						"additionalProperties": false
					}
				},
				"show_desktop": {
					"type": "boolean",
					"description": "Optional. Set true to display a clickable Cloud Desktop entry chip below this bubble so the user can jump straight into the assistant's desktop sandbox."
				},
				"desktop_label": {
					"type": "string",
					"description": "Optional short label for the Cloud Desktop entry chip (e.g. '打开云桌面', '查看浏览器')."
				}
			},
			"required": ["content"],
			"additionalProperties": false
		}`),
	}
}

func (t *SendMessageTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Content       string   `json:"content"`
		ReplyToSeq    *int64   `json:"reply_to_seq"`
		AttachmentIDs []string `json:"attachment_ids"`
		WebSources    []struct {
			Title string `json:"title"`
			URL   string `json:"url"`
		} `json:"web_sources"`
		ShowDesktop  *bool  `json:"show_desktop"`
		DesktopLabel string `json:"desktop_label"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid arguments: %v"}`, err)}, nil
	}
	content := strings.TrimSpace(args.Content)
	if content == "" && len(args.AttachmentIDs) == 0 {
		return agent.ToolResult{IsError: true, Output: `{"error":"content or attachment_ids is required"}`}, nil
	}

	var parts []chat.MessagePart
	if content != "" {
		parts = append(parts, chat.MessagePart{Type: "text", Text: content})
	}
	for _, rawID := range args.AttachmentIDs {
		aid, err := id.Parse(strings.TrimSpace(rawID))
		if err != nil {
			return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid attachment_id %q"}`, rawID)}, nil
		}
		if t.media == nil {
			return agent.ToolResult{IsError: true, Output: `{"error":"media service is not configured"}`}, nil
		}
		asset, err := t.media.GetAsset(ctx, execCtx.UserID, aid)
		if err != nil || asset.UploadStatus != media.UploadStatusUploaded {
			return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"attachment %s is unavailable"}`, aid)}, nil
		}
		kind := "file"
		switch strings.ToLower(strings.TrimSpace(asset.MimeType)) {
		case "image/png", "image/jpeg", "image/webp", "image/gif":
			kind = "image"
		}
		parts = append(parts, chat.MessagePart{
			Type:     kind,
			AssetID:  &aid,
			MimeType: asset.MimeType,
			Filename: asset.Filename,
		})
	}
	if len(args.WebSources) > 0 {
		type cleanSource struct {
			Title string `json:"title,omitempty"`
			URL   string `json:"url"`
		}
		cleaned := make([]cleanSource, 0, min(len(args.WebSources), 4))
		for _, src := range args.WebSources {
			u := strings.TrimSpace(src.URL)
			if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
				continue
			}
			cleaned = append(cleaned, cleanSource{
				Title: strings.TrimSpace(src.Title),
				URL:   u,
			})
			if len(cleaned) >= 4 {
				break
			}
		}
		if len(cleaned) > 0 {
			if rawSources, err := json.Marshal(cleaned); err == nil {
				parts = append(parts, chat.MessagePart{
					Type: "web_sources",
					Data: rawSources,
				})
			}
		}
	}

	attachDesktop := (args.ShowDesktop != nil && *args.ShowDesktop) ||
		(args.ShowDesktop == nil && execCtx.SuggestDesktopEntry)
	if attachDesktop {
		label := strings.TrimSpace(args.DesktopLabel)
		if runes := []rune(label); len(runes) > 32 {
			label = string(runes[:32])
		}
		payload := struct {
			Label string `json:"label,omitempty"`
		}{Label: label}
		if rawDesktop, err := json.Marshal(payload); err == nil {
			parts = append(parts, chat.MessagePart{
				Type: "desktop_entry",
				Data: rawDesktop,
			})
		}
	}

	rID := execCtx.RunID
	tcID := execCtx.ToolCallID
	msg, err := t.chat.CreateAssistantMessage(ctx, execCtx.UserID, execCtx.AssistantID, &rID, &tcID, content, parts, args.ReplyToSeq)
	if err != nil {
		return agent.ToolResult{}, err
	}

	// Trigger Expo Push when the user has no active WebSocket connections.
	if t.push != nil && t.userMeta != nil && (t.realtime == nil || !t.realtime.HasActiveConnections(ctx, execCtx.UserID)) {
		if tokens, err := t.userMeta.ListActivePushTokens(ctx, execCtx.UserID); err == nil && len(tokens) > 0 {
			preview := content
			if len(preview) > 140 {
				preview = preview[:140] + "..."
			}
			_ = t.push.SendMessagePush(ctx, tokens, execCtx.Assistant.Name, preview, map[string]any{
				"assistant_id": execCtx.AssistantID.String(),
				"message_id":   msg.ID.String(),
				"seq":          msg.Seq,
			})
		}
	}

	out, _ := json.Marshal(map[string]any{
		"ok":         true,
		"message_id": msg.ID.String(),
		"seq":        msg.Seq,
		"sent_at":    msg.CreatedAt,
	})
	mID := msg.ID
	return agent.ToolResult{
		Output:        string(out),
		SentMessageID: &mID,
	}, nil
}

// Helper ensuring uuid import stays clean across builds.
var _ = uuid.Nil
