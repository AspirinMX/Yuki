package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/google/uuid"
)

// TimelineReadTool lets the agent inspect historical user/assistant messages by seq range
// (e.g. verbatim quotes that were compacted into an earlier epoch).
type TimelineReadTool struct {
	chat agent.ChatService
}

func NewTimelineReadTool(chatSvc agent.ChatService) *TimelineReadTool {
	return &TimelineReadTool{chat: chatSvc}
}

func (t *TimelineReadTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "timeline_read",
		ProgramAccess: agent.ProgramRead,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description:   "Read historical chat messages from this assistant's continuous timeline by inclusive sequence range [from_seq, to_seq], with attachment IDs for sandbox_file_import.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"from_seq": {"type": "integer", "minimum": 1},
				"to_seq": {"type": "integer", "minimum": 1},
				"limit": {"type": "integer", "minimum": 1, "maximum": 100}
			},
			"required": ["from_seq", "to_seq"],
			"additionalProperties": false
		}`),
	}
}

func (t *TimelineReadTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		FromSeq int64 `json:"from_seq"`
		ToSeq   int64 `json:"to_seq"`
		Limit   int   `json:"limit"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid arguments: %v"}`, err)}, nil
	}
	if args.FromSeq <= 0 || args.ToSeq < args.FromSeq {
		return agent.ToolResult{IsError: true, Output: `{"error":"invalid seq range"}`}, nil
	}
	if args.Limit <= 0 || args.Limit > 100 {
		args.Limit = 50
	}
	msgs, err := t.chat.ListMessagesRange(ctx, execCtx.UserID, execCtx.AssistantID, args.FromSeq, args.ToSeq, args.Limit)
	if err != nil {
		return agent.ToolResult{}, err
	}
	type attachment struct {
		AssetID  uuid.UUID `json:"asset_id"`
		Filename string    `json:"filename,omitempty"`
		MimeType string    `json:"mime_type,omitempty"`
	}
	type item struct {
		Attachments []attachment `json:"attachments,omitempty"`
		Seq         int64        `json:"seq"`
		Role        string       `json:"role"`
		Content     string       `json:"content"`
		CreatedAt   string       `json:"created_at"`
	}
	out := make([]item, 0, len(msgs))
	for _, m := range msgs {
		var attachments []attachment
		for _, p := range m.Parts {
			if p.AssetID != nil {
				attachments = append(attachments, attachment{*p.AssetID, p.Filename, p.MimeType})
			}
		}
		out = append(out, item{
			Attachments: attachments,
			Seq:         m.Seq,
			Role:        m.Role,
			Content:     m.ContentText,
			CreatedAt:   m.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	b, _ := json.Marshal(map[string]any{"messages": out})
	return agent.ToolResult{Output: string(b)}, nil
}
