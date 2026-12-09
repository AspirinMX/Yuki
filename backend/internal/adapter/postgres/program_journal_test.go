package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/jsworker"
	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/agent/tools"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/codeexec"
	"github.com/AspirinMX/yuki/pkg/id"
)

func sandboxTestDB(t *testing.T) (*postgres.DB, uuid.UUID, uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("YUKI_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set YUKI_TEST_POSTGRES_URL for PostgreSQL integration coverage")
	}
	ctx := t.Context()
	db, err := postgres.Open(ctx, dsn)
	require.NoError(t, err)
	require.NoError(t, db.Migrate(ctx, "up"))
	t.Cleanup(db.Close)
	userID, assistantID := id.New(), id.New()
	_, err = db.Pool.Exec(ctx, `INSERT INTO users (id,email,username,password_hash,display_name) VALUES ($1,$2,$3,$4,$5)`, userID, userID.String()+"@test.local", "u"+userID.String(), "x", "test")
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `INSERT INTO assistants (id,user_id,name,system_prompt) VALUES ($1,$2,$3,$4)`, assistantID, userID, "test", "test")
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = db.Pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) })
	return db, userID, assistantID
}

func TestProgramStepRetriesWithoutSendingTwice(t *testing.T) {
	const source = `
const invalid = await tools.schedule_list({ unknown: true }).then(() => false, () => true);
if (!invalid) throw new Error("Host accepted invalid tool arguments");
const denied = await tools.reviewed_action({}).then(() => false, err => err.message.includes("blocked_by_reviewer"));
if (!denied) throw new Error("Host did not enforce the review decision");
await tools.send_message({ content: "One message" });
console.log("ignored debug output");
export default { complete: true };
`
	for _, interrupted := range []bool{false, true} {
		name := "replay_completed_result"
		if interrupted {
			name = "stop_before_replaying_an_indeterminate_program"
		}
		t.Run(name, func(t *testing.T) {
			db, uid, aid := sandboxTestDB(t)
			ctx := t.Context()
			journal := &failingProgramJournal{AgentRepository: postgres.NewAgentRepository(db), interrupt: interrupted}
			chatService := chat.NewService(postgres.NewChatRepository(db), nil, nil, nil, nil)
			var worker *jsworker.Client
			if addr := os.Getenv("YUKI_TEST_JS_WORKER_ADDR"); addr != "" {
				var err error
				worker, err = jsworker.NewClient(jsworker.Config{Address: addr, Token: os.Getenv("YUKI_TEST_JS_WORKER_TOKEN")})
				require.NoError(t, err)
				t.Cleanup(func() { _ = worker.Close() })
			}
			executions := 0
			executor := testProgramExecutor{execute: func(ctx context.Context, in codeexec.Request, program codeexec.Program) (codeexec.Result, error) {
				executions++
				require.Equal(t, map[string]bool{
					"send_message": false, "schedule_list": true, "schedule_create": false, "schedule_delete": false, "reviewed_action": false,
				}, program.Tools)
				if worker != nil {
					return worker.ExecuteProgram(ctx, in, program)
				}
				_, err := program.Call(ctx, 1, "schedule_list", json.RawMessage(`{"unknown":true}`))
				require.ErrorContains(t, err, "invalid arguments")
				_, err = program.Call(ctx, 2, "reviewed_action", json.RawMessage(`{}`))
				require.ErrorContains(t, err, "blocked_by_reviewer")
				_, err = program.Call(ctx, 3, "send_message", json.RawMessage(`{"content":"One message"}`))
				require.NoError(t, err)
				return codeexec.Result{OK: true, ResultJSON: `{"complete":true}`, Logs: []string{"ignored debug output"}}, nil
			}}
			modelRequests := 0
			mode := agent.PTCOnly
			if interrupted {
				mode = agent.PTCMixed
			}
			llm := programTestLLM(func(req agent.LLMRequest) agent.LLMResponse {
				modelRequests++
				if mode == agent.PTCOnly {
					require.Len(t, req.Tools, 1)
					require.Equal(t, "run_code", req.Tools[0].Name)
				} else {
					require.Len(t, req.Tools, 6)
				}
				require.Contains(t, req.Instructions, "tools.send_message(args)")
				require.Contains(t, req.Instructions, "tools.schedule_list(args)")
				args, err := json.Marshal(map[string]any{"code": source, "timeout_ms": 10000})
				require.NoError(t, err)
				return agent.LLMResponse{OutputItems: []agent.LLMInputItem{{Type: "function_call", CallID: "script-1", Name: "run_code", Arguments: string(args)}}}
			})
			engine := agent.NewEngine(agent.EngineDeps{
				Config: agent.EngineConfig{PTCMode: mode}, Store: journal, ProgramJournal: journal, Chat: chatService, LLM: llm,
				Tools: append(tools.NewScheduleTools(chatService), tools.NewRunCodeTool(codeexec.NewService(executor)),
					tools.NewSendMessageTool(chatService, nil, nil, nil, nil), reviewedProgramTool{}),
			})
			run, err := engine.StartRun(ctx, uid, aid, "test-workflow", "user_message")
			require.NoError(t, err)
			in := agent.StepInput{RunID: run.ID, UserID: uid, AssistantID: aid, StepNo: 1}
			_, err = engine.ExecuteStep(ctx, in, nil)
			require.ErrorContains(t, err, "injected failure")
			result, err := engine.ExecuteStep(ctx, in, nil)
			if interrupted {
				require.ErrorContains(t, err, "previous run_code")
				require.NoError(t, engine.FinishRun(ctx, uid, aid, run.ID, "failed", err.Error()))
			} else {
				require.NoError(t, err)
				require.Equal(t, 1, result.ToolCallCnt)
				completed, err := engine.ExecuteStep(ctx, in, nil)
				require.NoError(t, err)
				require.Equal(t, result, completed)
			}
			require.Equal(t, 1, modelRequests)
			require.Equal(t, 1, executions)
			trace, err := journal.GetRunTrace(ctx, uid, run.ID)
			require.NoError(t, err)
			require.Len(t, trace.ToolCalls, 4)
			parent, invalid, denied, sent := trace.ToolCalls[0], trace.ToolCalls[1], trace.ToolCalls[2], trace.ToolCalls[3]
			require.Equal(t, "script-1", parent.ProviderCallID)
			require.NotNil(t, invalid.ParentToolCallID)
			require.Equal(t, parent.ID, *invalid.ParentToolCallID)
			require.Equal(t, "failed", invalid.Status)
			require.Equal(t, "blocked_by_reviewer", denied.Status)
			require.Equal(t, "deny", denied.ReviewDecision)
			require.Equal(t, parent.ID, *sent.ParentToolCallID)
			require.Empty(t, sent.ProviderCallID)
			require.EqualValues(t, 3, *sent.ProgramCallIndex)
			require.Equal(t, "succeeded", sent.Status)
			var messages int
			require.NoError(t, db.Pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE run_id = $1`, run.ID).Scan(&messages))
			require.Equal(t, 1, messages)
			if interrupted {
				require.Equal(t, "outcome_unknown", parent.Status)
				return
			}
			require.Equal(t, "succeeded", parent.Status)
			items, err := journal.ListContextItems(ctx, uid, aid, parent.Epoch)
			require.NoError(t, err)
			var outputs int
			for _, item := range items {
				if item.ItemType == "function_call_output" {
					outputs++
					require.Equal(t, parent.ID, *item.RefToolCallID)
					require.Contains(t, string(item.Payload), "complete")
					require.NotContains(t, string(item.Payload), "ignored debug output")
				}
			}
			require.Equal(t, 1, outputs)
		})
	}
}

type reviewedProgramTool struct{}

func (reviewedProgramTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name: "reviewed_action", ProgramAccess: agent.ProgramSerial, Risk: agent.RiskReviewRequired,
		Parameters: json.RawMessage(`{"type":"object"}`),
	}
}

func (reviewedProgramTool) Execute(context.Context, agent.ToolExecContext, json.RawMessage) (agent.ToolResult, error) {
	return agent.ToolResult{}, errors.New("tool executed without approval")
}

type programTestLLM func(agent.LLMRequest) agent.LLMResponse

func (f programTestLLM) StreamResponse(_ context.Context, req agent.LLMRequest, _ func(agent.LLMInputItem), _ func()) (agent.LLMResponse, error) {
	return f(req), nil
}

type testProgramExecutor struct {
	execute func(context.Context, codeexec.Request, codeexec.Program) (codeexec.Result, error)
}

func (testProgramExecutor) Execute(context.Context, codeexec.Request) (codeexec.Result, error) {
	return codeexec.Result{}, errors.New("unexpected unary execution")
}

func (e testProgramExecutor) ExecuteProgram(ctx context.Context, in codeexec.Request, program codeexec.Program) (codeexec.Result, error) {
	return e.execute(ctx, in, program)
}

type failingProgramJournal struct {
	*postgres.AgentRepository
	interrupt bool
	failed    bool
}

func (s *failingProgramJournal) CompleteToolCall(ctx context.Context, call agent.ToolCallRecord) error {
	if s.interrupt && call.ToolName == "run_code" {
		return errors.New("injected failure recording script result")
	}
	return s.AgentRepository.CompleteToolCall(ctx, call)
}

func (s *failingProgramJournal) PersistStep(ctx context.Context, batch agent.PersistStepBatch) error {
	if !s.failed {
		s.failed = true
		return errors.New("injected failure saving model context")
	}
	return s.AgentRepository.PersistStep(ctx, batch)
}
