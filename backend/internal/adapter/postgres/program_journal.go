package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

const toolCallColumns = `id, user_id, assistant_id, run_id, epoch, step_no, provider_call_id, tool_name, arguments,
	status, review_decision, review_reason, output_content, sent_message_id, duration_ms, started_at, finished_at,
	parent_tool_call_id, program_call_index, inspect_assets`

func (r *AgentRepository) LoadProgramPlan(ctx context.Context, in agent.StepInput) (*agent.ProgramPlan, error) {
	var payload, result []byte
	err := r.db.Pool.QueryRow(ctx, `
		SELECT s.plan, s.result FROM agent_program_steps s
		JOIN agent_runs r ON r.id = s.run_id
		WHERE s.run_id = $1 AND s.step_no = $2 AND r.user_id = $3 AND r.assistant_id = $4
	`, in.RunID, in.StepNo, in.UserID, in.AssistantID).Scan(&payload, &result)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var plan agent.ProgramPlan
	if result != nil {
		return &plan, json.Unmarshal(result, &plan.Completed)
	}
	return &plan, json.Unmarshal(payload, &plan)
}

func (r *AgentRepository) SaveProgramPlan(ctx context.Context, in agent.StepInput, plan agent.ProgramPlan) (agent.ProgramPlan, error) {
	payload, err := json.Marshal(plan)
	if err != nil {
		return agent.ProgramPlan{}, err
	}
	if _, err := r.db.Pool.Exec(ctx, `
		INSERT INTO agent_program_steps (run_id, step_no, plan)
		SELECT id, $2, $5::jsonb FROM agent_runs
		WHERE id = $1 AND user_id = $3 AND assistant_id = $4 AND status = 'running' AND total_steps < $2
		ON CONFLICT (run_id, step_no) DO NOTHING
	`, in.RunID, in.StepNo, in.UserID, in.AssistantID, payload); err != nil {
		return agent.ProgramPlan{}, err
	}
	saved, err := r.LoadProgramPlan(ctx, in)
	if err != nil {
		return agent.ProgramPlan{}, err
	}
	if saved == nil {
		return agent.ProgramPlan{}, domain.ErrNotFound
	}
	return *saved, nil
}

func (r *AgentRepository) ReserveToolCall(ctx context.Context, call agent.ToolCallRecord) (*agent.ToolCallRecord, int, error) {
	var previous *agent.ToolCallRecord
	var index int
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		// Serialize reservations so nested and top-level calls share the same run-wide policy index.
		var runID uuid.UUID
		if err := tx.QueryRow(ctx, `
			SELECT id FROM agent_runs WHERE id = $1 AND user_id = $2 AND assistant_id = $3
			AND status = 'running' AND total_steps < $4 FOR UPDATE
		`, call.RunID, call.UserID, call.AssistantID, call.StepNo).Scan(&runID); err != nil {
			return err
		}
		argsJSON := sanitizeJSONB(call.Arguments)
		record, err := r.scanToolCall(tx.QueryRow(ctx, `
			SELECT `+toolCallColumns+` FROM tool_calls
			WHERE id = $1 AND tool_name = $2 AND arguments = $3::jsonb AND run_id = $4
		`, call.ID, call.ToolName, argsJSON, runID))
		if err == nil {
			previous = &record
			return nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM tool_calls WHERE assistant_id = $1 AND run_id = $2
		`, call.AssistantID, runID).Scan(&index); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO tool_calls (id, user_id, assistant_id, run_id, epoch, step_no, provider_call_id, tool_name,
			    arguments, status, review_decision, started_at, parent_tool_call_id, program_call_index)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, 'running', 'skipped', $10, $11, $12)
		`, call.ID, call.UserID, call.AssistantID, runID, call.Epoch, call.StepNo, call.ProviderCallID, call.ToolName,
			argsJSON, call.StartedAt, call.ParentToolCallID, call.ProgramCallIndex)
		return err
	})
	return previous, index, err
}

func (r *AgentRepository) CompleteToolCall(ctx context.Context, call agent.ToolCallRecord) error {
	assets, err := json.Marshal(call.InspectAssets)
	if err != nil {
		return err
	}
	// PostgreSQL text rejects NUL bytes, which tool output can contain.
	output := sanitizeText(call.OutputContent)
	reason := sanitizeText(call.ReviewReason)
	tag, err := r.db.Pool.Exec(ctx, `
		UPDATE tool_calls SET status = $2, review_decision = $3, review_reason = $4, output_content = $5,
		    sent_message_id = $6, duration_ms = $7, finished_at = $8, inspect_assets = $9::jsonb
		WHERE id = $1 AND status IN ('running', 'outcome_unknown')
	`, call.ID, call.Status, call.ReviewDecision, reason, output, call.SentMessageID, call.DurationMS, call.FinishedAt, assets)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("tool call %s is not reserved", call.ID)
	}
	return nil
}

func (r *AgentRepository) CountPriorToolCalls(ctx context.Context, assistantID, runID uuid.UUID, stepNo int) (int, error) {
	var count int
	err := r.db.Pool.QueryRow(ctx, `
		SELECT count(*) FROM tool_calls WHERE assistant_id = $1 AND run_id = $2 AND step_no < $3
	`, assistantID, runID, stepNo).Scan(&count)
	return count, err
}

var _ agent.ProgramJournal = (*AgentRepository)(nil)

// sanitizeJSONB makes tool arguments safe for PostgreSQL jsonb. PostgreSQL
// rejects NUL bytes and invalid UTF-8 in text/jsonb values; models can emit
// both when a tool is asked to manipulate binary files.
func sanitizeJSONB(raw []byte) []byte {
	if len(raw) == 0 {
		return []byte("{}")
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return []byte("{}")
	}
	v = sanitizeJSONValue(v)
	clean, err := json.Marshal(v)
	if err != nil {
		return []byte("{}")
	}
	return clean
}

func sanitizeJSONValue(v any) any {
	switch x := v.(type) {
	case string:
		return strings.ReplaceAll(strings.ToValidUTF8(x, "�"), "\x00", "�")
	case []any:
		for i := range x {
			x[i] = sanitizeJSONValue(x[i])
		}
		return x
	case map[string]any:
		for k, val := range x {
			x[k] = sanitizeJSONValue(val)
		}
		return x
	default:
		return v
	}
}

func sanitizeText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "�")
}
