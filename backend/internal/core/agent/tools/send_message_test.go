package tools_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/agent/tools"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/pkg/id"
)

type captureChatSvc struct {
	agent.ChatService
	lastParts []chat.MessagePart
}

func (c *captureChatSvc) CreateAssistantMessage(_ context.Context, userID, assistantID uuid.UUID, _ *uuid.UUID, _ *uuid.UUID, content string, parts []chat.MessagePart, _ *int64) (chat.Message, error) {
	c.lastParts = parts
	return chat.Message{
		ID:          id.New(),
		UserID:      userID,
		AssistantID: assistantID,
		Seq:         1,
		Role:        "assistant",
		ContentText: content,
		Parts:       parts,
		CreatedAt:   time.Now().UTC(),
	}, nil
}

func TestSendMessageDesktopEntryExplicitAndAuto(t *testing.T) {
	chatSvc := &captureChatSvc{}
	tool := tools.NewSendMessageTool(chatSvc, nil, nil, nil, nil)
	baseCtx := agent.ToolExecContext{
		UserID:      id.New(),
		AssistantID: id.New(),
		RunID:       id.New(),
		ToolCallID:  id.New(),
	}

	// 1. Explicit show_desktop + custom label
	res, err := tool.Execute(context.Background(), baseCtx, json.RawMessage(`{"content":"云桌面已准备好","show_desktop":true,"desktop_label":"查看浏览器"}`))
	require.NoError(t, err)
	require.False(t, res.IsError)
	var desktopPart *chat.MessagePart
	for i := range chatSvc.lastParts {
		if chatSvc.lastParts[i].Type == "desktop_entry" {
			desktopPart = &chatSvc.lastParts[i]
		}
	}
	require.NotNil(t, desktopPart)
	var payload map[string]string
	require.NoError(t, json.Unmarshal(desktopPart.Data, &payload))
	require.Equal(t, "查看浏览器", payload["label"])

	// 2. Auto-attach when SuggestDesktopEntry is set and show_desktop is omitted
	autoCtx := baseCtx
	autoCtx.SuggestDesktopEntry = true
	res, err = tool.Execute(context.Background(), autoCtx, json.RawMessage(`{"content":"脚本跑完了"}`))
	require.NoError(t, err)
	require.False(t, res.IsError)
	found := false
	for _, p := range chatSvc.lastParts {
		if p.Type == "desktop_entry" {
			found = true
		}
	}
	require.True(t, found)

	// 3. Explicit show_desktop=false suppresses auto-attach
	res, err = tool.Execute(context.Background(), autoCtx, json.RawMessage(`{"content":"顺便补充一句","show_desktop":false}`))
	require.NoError(t, err)
	require.False(t, res.IsError)
	for _, p := range chatSvc.lastParts {
		require.NotEqual(t, "desktop_entry", p.Type)
	}
}
