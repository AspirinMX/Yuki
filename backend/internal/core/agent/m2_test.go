package agent_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

type riskyTool struct {
	executed atomic.Int32
}

func (r *riskyTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:        "delete_prod_database",
		Risk:        agent.RiskReviewRequired,
		Source:      "mcp",
		Description: "High-risk destructive action",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"target":{"type":"string"}}}`),
	}
}

func (r *riskyTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	r.executed.Add(1)
	return agent.ToolResult{Output: `{"deleted":true}`}, nil
}

func TestReviewAgentBlocksUnsafeToolAndRecordsAudit(t *testing.T) {
	ctx := context.Background()
	userID := id.New()
	asstID := id.New()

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
			{ID: id.New(), UserID: userID, AssistantID: asstID, Seq: 1, Role: chat.RoleUser, ContentText: "Just check server status"},
		},
	}
	store := newMemAgentStore(&chatStub.asst.CurrentEpoch)
	rt := &riskyTool{}

	reviewerLLM := &scriptedLLM{
		handler: func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			return agent.LLMResponse{
				ID: "rev_1",
				OutputItems: []agent.LLMInputItem{
					{
						Type: "message",
						Role: "assistant",
						Content: []agent.ContentPart{
							{Type: "output_text", Text: `{"allow": false, "reason": "User only asked to check status, not delete production DB"}`},
						},
					},
				},
			}, nil
		},
	}
	reviewer := agent.NewLLMReviewer(reviewerLLM, domain.DefaultModelName, domain.ReasoningLow)

	mainLLM := &scriptedLLM{
		handler: func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			if callIdx == 0 {
				fc := agent.LLMInputItem{
					Type:      "function_call",
					CallID:    "call_risky",
					Name:      "delete_prod_database",
					Arguments: `{"target":"prod"}`,
				}
				if onItemDone != nil {
					onItemDone(fc)
				}
				return agent.LLMResponse{ID: "r1", OutputItems: []agent.LLMInputItem{fc}}, nil
			}
			// Step 2: verify main agent received the blocked_by_reviewer feedback in function_call_output!
			foundBlocked := false
			for _, it := range req.Input {
				if it.Type == "function_call_output" && it.CallID == "call_risky" {
					require.Contains(t, it.Output, "blocked_by_reviewer")
					require.Contains(t, it.Output, "not delete production DB")
					foundBlocked = true
				}
			}
			require.True(t, foundBlocked)
			return agent.LLMResponse{
				ID:          "r2",
				OutputItems: []agent.LLMInputItem{{Type: "message", Role: "assistant", Content: []agent.ContentPart{{Type: "output_text", Text: "acknowledged"}}}},
			}, nil
		},
	}

	engine := agent.NewEngine(agent.EngineDeps{
		Store:    store,
		LLM:      mainLLM,
		Chat:     chatStub,
		Reviewer: reviewer,
		Tools:    []agent.Tool{rt},
	})

	run, err := engine.RunLoopToIdle(ctx, userID, asstID, "wf-rev", "user_message", agent.StepInbox{NewUserMsgSeqs: []int64{1}}, nil)
	require.NoError(t, err)
	require.Equal(t, "completed", run.Status)
	require.Equal(t, int32(0), rt.executed.Load(), "blocked tool must NOT execute")
	require.Len(t, store.toolCalls, 1)
	require.Equal(t, "blocked_by_reviewer", store.toolCalls[0].Status)
	require.Equal(t, "deny", store.toolCalls[0].ReviewDecision)
	require.Contains(t, store.toolCalls[0].ReviewReason, "not delete production DB")
}
