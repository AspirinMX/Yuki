package agent_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/pkg/id"
)

type spyAgentAudit struct {
	mu     sync.Mutex
	events []audit.Event
}

func (s *spyAgentAudit) RecordHighVolume(_ context.Context, ev audit.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, ev)
	return nil
}

type spyReviewer struct {
	mu    sync.Mutex
	calls int
	allow bool
}

func (r *spyReviewer) ReviewToolCall(_ context.Context, _ agent.ReviewRequest) (agent.ReviewDecision, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.allow {
		return agent.ReviewDecision{Allow: true, Reason: "approved by reviewer"}, nil
	}
	return agent.ReviewDecision{Allow: false, Reason: "unsafe command"}, nil
}

type dummyTool struct {
	name     string
	risk     agent.ToolRisk
	executed int
}

func (d *dummyTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:       d.name,
		Parameters: json.RawMessage(`{"type":"object"}`),
		Risk:       d.risk,
	}
}

func (d *dummyTool) Execute(_ context.Context, _ agent.ToolExecContext, _ json.RawMessage) (agent.ToolResult, error) {
	d.executed++
	return agent.ToolResult{Output: `{"ok":true}`}, nil
}

func TestToolAVCBlocksBeforeReviewerAndDynamicEscalationEmitsAudit(t *testing.T) {
	uid := id.New()
	aid := id.New()
	chatStub := &memChatStub{
		asst: chat.Assistant{
			ID:           aid,
			UserID:       uid,
			Name:         "Yuki",
			ModelName:    domain.DefaultModelName,
			ModelConfig:  chat.DefaultModelConfig(),
			CurrentEpoch: 1,
		},
	}
	store := newMemAgentStore(&chatStub.asst.CurrentEpoch)

	// Hot-loaded risk policy v3:
	// - Blocks "sandbox_shell_exec" when arguments match `rm -rf /`
	// - Escalates normally safe tool "safe_lookup" to Review Agent
	riskSvc := risk.NewService(nil, "", "")
	spec := risk.DefaultPolicySpec()
	spec.ToolAVC.BlockedArgPatterns = []string{`rm\s+-rf\s+/`}
	spec.ToolAVC.ReviewRequiredTools = []string{"safe_lookup"}
	applied, err := riskSvc.ApplyStreamedPolicy(risk.Policy{Version: 3, Active: true, Spec: spec})
	require.NoError(t, err)
	require.True(t, applied)

	auditSpy := &spyAgentAudit{}
	revSpy := &spyReviewer{allow: true}
	shellTool := &dummyTool{name: "sandbox_shell_exec", risk: agent.RiskReviewRequired}
	safeTool := &dummyTool{name: "safe_lookup", risk: agent.RiskSafe}

	llm := &scriptedLLM{
		handler: func(callIdx int, _ agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			if callIdx == 0 {
				fc1 := agent.LLMInputItem{Type: "function_call", CallID: "c1", Name: "sandbox_shell_exec", Arguments: `{"command":"rm -rf /etc"}`}
				fc2 := agent.LLMInputItem{Type: "function_call", CallID: "c2", Name: "safe_lookup", Arguments: `{"query":"status"}`}
				if onItemDone != nil {
					onItemDone(fc1)
					onItemDone(fc2)
				}
				return agent.LLMResponse{ID: "resp_1", OutputItems: []agent.LLMInputItem{fc1, fc2}}, nil
			}
			return agent.LLMResponse{
				ID: "resp_2",
				OutputItems: []agent.LLMInputItem{
					{Type: "message", Role: "assistant", Content: []agent.ContentPart{{Type: "output_text", Text: "done"}}},
				},
			}, nil
		},
	}

	eng := agent.NewEngine(agent.EngineDeps{
		Store:    store,
		LLM:      llm,
		Chat:     chatStub,
		Reviewer: revSpy,
		ToolAVC:  riskSvc,
		Audit:    auditSpy,
		Tools:    []agent.Tool{shellTool, safeTool},
	})

	run, err := eng.RunLoopToIdle(context.Background(), uid, aid, "wf-avc", "user_message", agent.StepInbox{}, nil)
	require.NoError(t, err)
	require.Equal(t, "completed", run.Status)

	// sandbox_shell_exec was blocked by Tool AVC before reaching Review Agent or Execute().
	require.Equal(t, 0, shellTool.executed)
	// safe_lookup was dynamically escalated by policy to Review Agent (1 call) and allowed to execute.
	require.Equal(t, 1, revSpy.calls)
	require.Equal(t, 1, safeTool.executed)

	// Verify both tool_call_avc audit events were emitted (policy_denied + review_allow).
	require.Len(t, auditSpy.events, 2)
	actions := map[string]bool{}
	for _, ev := range auditSpy.events {
		require.Equal(t, audit.CategoryToolCallAVC, ev.Category)
		actions[ev.Action] = true
	}
	require.True(t, actions["tool.avc.policy_denied"])
	require.True(t, actions["tool.avc.review_allow"])
}
