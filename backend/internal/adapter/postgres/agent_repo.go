package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/pagination"
)

// AgentRepository implements agent.Store backed by PostgreSQL.
type AgentRepository struct {
	db *DB
}

func NewAgentRepository(db *DB) *AgentRepository {
	return &AgentRepository{db: db}
}

func (r *AgentRepository) CreateRun(ctx context.Context, run agent.Run) (agent.Run, error) {
	var out agent.Run
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, run.UserID, run.AssistantID); err != nil {
			return err
		}
		var err error
		out, err = r.scanRun(tx.QueryRow(ctx, `
		INSERT INTO agent_runs (id, user_id, assistant_id, workflow_id, trigger_type, status, total_steps, started_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, user_id, assistant_id, workflow_id, trigger_type, status, total_steps, soft_warned_at,
		          last_input_tokens, last_cached_tokens, last_output_tokens, error_info, started_at, finished_at
	`, run.ID, run.UserID, run.AssistantID, run.WorkflowID, run.TriggerType, run.Status, run.TotalSteps, run.StartedAt))
		return err
	})
	return out, err
}

func (r *AgentRepository) GetRun(ctx context.Context, userID, runID uuid.UUID) (agent.Run, error) {
	return r.scanRun(r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, assistant_id, workflow_id, trigger_type, status, total_steps, soft_warned_at,
		       last_input_tokens, last_cached_tokens, last_output_tokens, error_info, started_at, finished_at
		FROM agent_runs WHERE id = $1 AND user_id = $2
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = agent_runs.assistant_id AND a.deleted_at IS NULL)
	`, runID, userID))
}

func (r *AgentRepository) AdminGetRun(ctx context.Context, runID uuid.UUID) (agent.Run, error) {
	return r.scanRun(r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, assistant_id, workflow_id, trigger_type, status, total_steps, soft_warned_at,
		       last_input_tokens, last_cached_tokens, last_output_tokens, error_info, started_at, finished_at
		FROM agent_runs WHERE id = $1
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = agent_runs.assistant_id AND a.deleted_at IS NULL)
	`, runID))
}

func (r *AgentRepository) ListRuns(ctx context.Context, userID, assistantID uuid.UUID, limit, offset int) ([]agent.Run, error) {
	limit = pagination.ClampLimit(limit, 30, 100)
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, workflow_id, trigger_type, status, total_steps, soft_warned_at,
		       last_input_tokens, last_cached_tokens, last_output_tokens, error_info, started_at, finished_at
		FROM agent_runs
		WHERE user_id = $1 AND assistant_id = $2
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = $2 AND a.deleted_at IS NULL)
		ORDER BY started_at DESC
		LIMIT $3 OFFSET $4
	`, userID, assistantID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agent.Run
	for rows.Next() {
		run, err := r.scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func (r *AgentRepository) AdminListRuns(ctx context.Context, status string, minSteps, limit, offset int) ([]agent.Run, error) {
	limit = pagination.ClampLimit(limit, 50, 200)
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, workflow_id, trigger_type, status, total_steps, soft_warned_at,
		       last_input_tokens, last_cached_tokens, last_output_tokens, error_info, started_at, finished_at
		FROM agent_runs
		WHERE ($1 = '' OR status = $1)
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = agent_runs.assistant_id AND a.deleted_at IS NULL)
		  AND total_steps >= $2
		ORDER BY started_at DESC
		LIMIT $3 OFFSET $4
	`, status, minSteps, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agent.Run
	for rows.Next() {
		run, err := r.scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

func (r *AgentRepository) FinishRun(ctx context.Context, runID uuid.UUID, status string, errInfo json.RawMessage) error {
	var errBytes []byte
	if len(errInfo) > 0 {
		errBytes = []byte(errInfo)
	}
	_, err := r.db.Pool.Exec(ctx, `
		WITH finished AS (
			UPDATE agent_runs
			SET status = $2, error_info = COALESCE($3::jsonb, error_info), finished_at = now()
			WHERE id = $1 AND status = 'running'
			RETURNING id, assistant_id
		)
		UPDATE tool_calls AS tc
		SET status = 'outcome_unknown', finished_at = now(),
		    output_content = '{"error":"Run ended before the tool outcome was recorded"}',
		    duration_ms = LEAST(2147483647, GREATEST(0, EXTRACT(EPOCH FROM now() - tc.started_at) * 1000))::int
		FROM finished
		WHERE tc.assistant_id = finished.assistant_id AND tc.run_id = finished.id AND tc.status = 'running'
	`, runID, status, errBytes)
	return err
}

func (r *AgentRepository) GetRunTrace(ctx context.Context, userID, runID uuid.UUID) (agent.RunTrace, error) {
	run, err := r.GetRun(ctx, userID, runID)
	if err != nil {
		return agent.RunTrace{}, err
	}
	return r.loadTraceForRun(ctx, run)
}

func (r *AgentRepository) AdminGetRunTrace(ctx context.Context, runID uuid.UUID) (agent.RunTrace, error) {
	run, err := r.AdminGetRun(ctx, runID)
	if err != nil {
		return agent.RunTrace{}, err
	}
	return r.loadTraceForRun(ctx, run)
}

func (r *AgentRepository) loadTraceForRun(ctx context.Context, run agent.Run) (agent.RunTrace, error) {
	remRows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, run_id, epoch, step_no, trigger_kinds, core_rev_from, core_rev_to,
		       schedule_ids, user_msg_seqs, rendered_content, created_at
		FROM system_reminders
		WHERE run_id = $1
		ORDER BY step_no ASC, created_at ASC
	`, run.ID)
	if err != nil {
		return agent.RunTrace{}, err
	}
	defer remRows.Close()
	var reminders []agent.SystemReminderRecord
	for remRows.Next() {
		var rec agent.SystemReminderRecord
		if err := remRows.Scan(
			&rec.ID, &rec.UserID, &rec.AssistantID, &rec.RunID, &rec.Epoch, &rec.StepNo,
			&rec.TriggerKinds, &rec.CoreRevFrom, &rec.CoreRevTo, &rec.ScheduleIDs,
			&rec.UserMsgSeqs, &rec.RenderedContent, &rec.CreatedAt,
		); err != nil {
			return agent.RunTrace{}, err
		}
		reminders = append(reminders, rec)
	}
	if err := remRows.Err(); err != nil {
		return agent.RunTrace{}, err
	}

	tcRows, err := r.db.Pool.Query(ctx, `
		SELECT `+toolCallColumns+`
		FROM tool_calls
		WHERE run_id = $1
		ORDER BY step_no ASC, started_at ASC
	`, run.ID)
	if err != nil {
		return agent.RunTrace{}, err
	}
	defer tcRows.Close()
	var toolCalls []agent.ToolCallRecord
	for tcRows.Next() {
		tc, err := r.scanToolCall(tcRows)
		if err != nil {
			return agent.RunTrace{}, err
		}
		toolCalls = append(toolCalls, tc)
	}
	return agent.RunTrace{
		Run:       run,
		Reminders: reminders,
		ToolCalls: toolCalls,
	}, tcRows.Err()
}

func (r *AgentRepository) AdminListToolCalls(ctx context.Context, reviewDecision string, limit, offset int) ([]agent.ToolCallRecord, error) {
	limit = pagination.ClampLimit(limit, 50, 200)
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT `+toolCallColumns+`
		FROM tool_calls
		WHERE ($1 = '' OR review_decision = $1)
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = tool_calls.assistant_id AND a.deleted_at IS NULL)
		ORDER BY started_at DESC
		LIMIT $2 OFFSET $3
	`, reviewDecision, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agent.ToolCallRecord
	for rows.Next() {
		tc, err := r.scanToolCall(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, tc)
	}
	return out, rows.Err()
}

func (r *AgentRepository) GetAdminOverview(ctx context.Context) (agent.AdminOverview, error) {
	var ov agent.AdminOverview
	err := r.db.Pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM users),
			(SELECT count(*) FROM users WHERE status = 'active'),
			COALESCE((SELECT SUM(balance_after_usd_micros) FROM credit_ledger_entries e
				WHERE e.id = (SELECT id FROM credit_ledger_entries x
					WHERE x.user_id = e.user_id ORDER BY id DESC LIMIT 1)), 0),
			(SELECT count(*) FROM credit_accounts WHERE status = 'frozen'),
			(SELECT count(*) FROM assistants WHERE NOT archived AND deleted_at IS NULL),
			(SELECT count(*) FROM agent_runs WHERE status = 'running' AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = agent_runs.assistant_id AND a.deleted_at IS NULL)),
			(SELECT count(*) FROM agent_runs WHERE status = 'force_stopped' AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = agent_runs.assistant_id AND a.deleted_at IS NULL)),
			(SELECT count(*) FROM tool_calls WHERE review_decision = 'deny' AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = tool_calls.assistant_id AND a.deleted_at IS NULL)),
			COALESCE((SELECT AVG(CASE WHEN last_input_tokens > 0 THEN last_cached_tokens::float / last_input_tokens ELSE NULL END) FROM agent_runs WHERE EXISTS (SELECT 1 FROM assistants a WHERE a.id = agent_runs.assistant_id AND a.deleted_at IS NULL)), 0)
	`).Scan(
		&ov.TotalUsers, &ov.ActiveUsers, &ov.TotalBalanceUSDMicros, &ov.FrozenCreditAccounts,
		&ov.TotalAssistants, &ov.RunningLoops, &ov.ForceStoppedRuns, &ov.ReviewedDeniedTools, &ov.AvgCacheHitRatio,
	)
	return ov, err
}

func (r *AgentRepository) GetLatestCheckpoint(ctx context.Context, userID, assistantID uuid.UUID, epoch int) (*agent.ContextCheckpoint, error) {
	var cp agent.ContextCheckpoint
	err := r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, assistant_id, epoch, summary_text, core_baseline_snapshot, baseline_core_rev,
		       covers_until_item_id, covers_until_seq, token_count, created_at
		FROM context_checkpoints
		WHERE user_id = $1 AND assistant_id = $2
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = $2 AND a.deleted_at IS NULL) AND epoch = $3
	`, userID, assistantID, epoch).Scan(
		&cp.ID, &cp.UserID, &cp.AssistantID, &cp.Epoch, &cp.SummaryText, &cp.CoreBaselineSnapshot,
		&cp.BaselineCoreRev, &cp.CoversUntilItemID, &cp.CoversUntilSeq, &cp.TokenCount, &cp.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &cp, nil
}

func (r *AgentRepository) ListContextItems(ctx context.Context, userID, assistantID uuid.UUID, epoch int) ([]agent.ContextItem, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, run_id, epoch, step_no, item_type, model_name,
		       ref_message_id, ref_reminder_id, ref_tool_call_id, payload, search_text, core_rev_injected, token_count, created_at
		FROM context_items
		WHERE user_id = $1 AND assistant_id = $2
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = $2 AND a.deleted_at IS NULL) AND epoch = $3
		ORDER BY id ASC
	`, userID, assistantID, epoch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agent.ContextItem
	for rows.Next() {
		var ci agent.ContextItem
		var payload []byte
		if err := rows.Scan(
			&ci.ID, &ci.UserID, &ci.AssistantID, &ci.RunID, &ci.Epoch, &ci.StepNo, &ci.ItemType, &ci.ModelName,
			&ci.RefMessageID, &ci.RefReminderID, &ci.RefToolCallID, &payload, &ci.SearchText, &ci.CoreRevInjected, &ci.TokenCount, &ci.CreatedAt,
		); err != nil {
			return nil, err
		}
		ci.Payload = json.RawMessage(payload)
		out = append(out, ci)
	}
	return out, rows.Err()
}

func (r *AgentRepository) GetLastInjectedCoreRev(ctx context.Context, userID, assistantID uuid.UUID, epoch int) (int64, error) {
	var rev int64
	err := r.db.Pool.QueryRow(ctx, `
		SELECT GREATEST(
			COALESCE((SELECT MAX(core_rev_injected) FROM context_items WHERE user_id = $1 AND assistant_id = $2
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = $2 AND a.deleted_at IS NULL) AND epoch = $3), 0),
			COALESCE((SELECT baseline_core_rev FROM context_checkpoints WHERE user_id = $1 AND assistant_id = $2
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = $2 AND a.deleted_at IS NULL) AND epoch = $3), 0)
		)
	`, userID, assistantID, epoch).Scan(&rev)
	return rev, err
}

func (r *AgentRepository) GetLatestRunUsage(ctx context.Context, userID, assistantID uuid.UUID) (int, int, int, error) {
	var inTok, cacheTok, outTok int
	err := r.db.Pool.QueryRow(ctx, `
		SELECT last_input_tokens, last_cached_tokens, last_output_tokens
		FROM agent_runs
		WHERE user_id = $1 AND assistant_id = $2
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = $2 AND a.deleted_at IS NULL)
		ORDER BY started_at DESC LIMIT 1
	`, userID, assistantID).Scan(&inTok, &cacheTok, &outTok)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, 0, nil
	}
	return inTok, cacheTok, outTok, err
}

func (r *AgentRepository) PersistStep(ctx context.Context, batch agent.PersistStepBatch) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if batch.ProgramResult != nil {
			result, err := json.Marshal(batch.ProgramResult)
			if err != nil {
				return err
			}
			var completed []byte
			if err := tx.QueryRow(ctx, `
				SELECT result FROM agent_program_steps WHERE (run_id, step_no) = ($1, $2) FOR UPDATE
			`, batch.RunID, batch.StepNo).Scan(&completed); err != nil {
				return fmt.Errorf("lock program step: %w", err)
			}
			if completed != nil {
				return nil
			}
			if _, err := tx.Exec(ctx, `
				UPDATE agent_program_steps SET plan = NULL, result = $3::jsonb WHERE (run_id, step_no) = ($1, $2)
			`, batch.RunID, batch.StepNo, result); err != nil {
				return fmt.Errorf("save program step result: %w", err)
			}
		}
		if batch.Reminder != nil {
			rem := batch.Reminder
			kinds := rem.TriggerKinds
			if kinds == nil {
				kinds = []string{}
			}
			schedIDs := rem.ScheduleIDs
			if schedIDs == nil {
				schedIDs = []uuid.UUID{}
			}
			msgSeqs := rem.UserMsgSeqs
			if msgSeqs == nil {
				msgSeqs = []int64{}
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO system_reminders (id, user_id, assistant_id, run_id, epoch, step_no, trigger_kinds, core_rev_from, core_rev_to, schedule_ids, user_msg_seqs, rendered_content, created_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
			`, rem.ID, rem.UserID, rem.AssistantID, rem.RunID, rem.Epoch, rem.StepNo, kinds, rem.CoreRevFrom, rem.CoreRevTo, schedIDs, msgSeqs, rem.RenderedContent, rem.CreatedAt); err != nil {
				return fmt.Errorf("insert system_reminder: %w", err)
			}
		}

		for _, tc := range batch.ToolCalls {
			args := sanitizeJSONB(tc.Arguments)
			if _, err := tx.Exec(ctx, `
				INSERT INTO tool_calls (id, user_id, assistant_id, run_id, epoch, step_no, provider_call_id, tool_name, arguments, status, review_decision, review_reason, output_content, sent_message_id, duration_ms, started_at, finished_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10, $11, $12, $13, $14, $15, $16, $17)
			`, tc.ID, tc.UserID, tc.AssistantID, tc.RunID, tc.Epoch, tc.StepNo, tc.ProviderCallID, tc.ToolName, args, tc.Status, tc.ReviewDecision, sanitizeText(tc.ReviewReason), sanitizeText(tc.OutputContent), tc.SentMessageID, tc.DurationMS, tc.StartedAt, tc.FinishedAt); err != nil {
				return fmt.Errorf("insert tool_call %s: %w", tc.ToolName, err)
			}
		}

		for _, ci := range batch.ContextItems {
			if _, err := tx.Exec(ctx, `
				INSERT INTO context_items (user_id, assistant_id, run_id, epoch, step_no, item_type, model_name, ref_message_id, ref_reminder_id, ref_tool_call_id, payload, search_text, core_rev_injected, token_count, created_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12, $13, $14, $15)
			`, ci.UserID, ci.AssistantID, ci.RunID, ci.Epoch, ci.StepNo, ci.ItemType, ci.ModelName, ci.RefMessageID, ci.RefReminderID, ci.RefToolCallID, sanitizeJSONB(ci.Payload), ci.SearchText, ci.CoreRevInjected, ci.TokenCount, ci.CreatedAt); err != nil {
				return fmt.Errorf("insert context_item (%s): %w", ci.ItemType, err)
			}
		}

		tag, err := tx.Exec(ctx, `
			UPDATE agent_runs
			SET total_steps = $2,
			    soft_warned_at = COALESCE(soft_warned_at, $3),
			    last_input_tokens = $4,
			    last_cached_tokens = $5,
			    last_output_tokens = $6
			WHERE id = $1 AND (NOT $7::bool OR (status = 'running' AND total_steps < $2))
		`, batch.RunID, batch.StepNo, batch.SoftWarnedAt, batch.Usage.InputTokens, batch.Usage.CachedTokens, batch.Usage.OutputTokens, batch.ProgramResult != nil)
		if err != nil {
			return fmt.Errorf("update agent_run counters: %w", err)
		}
		if batch.ProgramResult != nil && tag.RowsAffected() != 1 {
			return fmt.Errorf("run %s cannot commit step %d", batch.RunID, batch.StepNo)
		}
		return nil
	})
}

func (r *AgentRepository) SaveCompactCheckpoint(ctx context.Context, cp agent.ContextCheckpoint, retainedItems []agent.ContextItem) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, cp.UserID, cp.AssistantID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO context_checkpoints (user_id, assistant_id, epoch, summary_text, core_baseline_snapshot, baseline_core_rev, covers_until_item_id, covers_until_seq, token_count, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		`, cp.UserID, cp.AssistantID, cp.Epoch, cp.SummaryText, cp.CoreBaselineSnapshot, cp.BaselineCoreRev, cp.CoversUntilItemID, cp.CoversUntilSeq, cp.TokenCount, cp.CreatedAt); err != nil {
			return fmt.Errorf("insert context_checkpoint: %w", err)
		}

		for _, ci := range retainedItems {
			if _, err := tx.Exec(ctx, `
				INSERT INTO context_items (user_id, assistant_id, run_id, epoch, step_no, item_type, model_name, ref_message_id, ref_reminder_id, ref_tool_call_id, payload, search_text, core_rev_injected, token_count, created_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12, $13, $14, $15)
			`, ci.UserID, ci.AssistantID, ci.RunID, cp.Epoch, ci.StepNo, ci.ItemType, ci.ModelName, ci.RefMessageID, ci.RefReminderID, ci.RefToolCallID, []byte(ci.Payload), ci.SearchText, ci.CoreRevInjected, ci.TokenCount, ci.CreatedAt); err != nil {
				return fmt.Errorf("copy retained context_item: %w", err)
			}
		}

		if _, err := tx.Exec(ctx, `
			UPDATE assistants SET current_epoch = $3, updated_at = now()
			WHERE id = $1 AND user_id = $2
		`, cp.AssistantID, cp.UserID, cp.Epoch); err != nil {
			return fmt.Errorf("advance assistant epoch: %w", err)
		}
		if err := enqueueSummaryTx(ctx, tx, cp.UserID, cp.AssistantID, cp.Epoch-1); err != nil {
			return fmt.Errorf("enqueue epoch summary: %w", err)
		}
		return nil
	})
}

func (r *AgentRepository) scanRun(row rowScanner) (agent.Run, error) {
	var run agent.Run
	var errRaw []byte
	err := row.Scan(
		&run.ID, &run.UserID, &run.AssistantID, &run.WorkflowID, &run.TriggerType, &run.Status,
		&run.TotalSteps, &run.SoftWarnedAt, &run.LastInputTokens, &run.LastCachedTokens,
		&run.LastOutputTokens, &errRaw, &run.StartedAt, &run.FinishedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return agent.Run{}, domain.ErrNotFound
	}
	if err != nil {
		return agent.Run{}, err
	}
	if len(errRaw) > 0 {
		run.ErrorInfo = json.RawMessage(errRaw)
	}
	return run, nil
}

func (r *AgentRepository) scanToolCall(row rowScanner) (agent.ToolCallRecord, error) {
	var tc agent.ToolCallRecord
	var argsRaw, assetsRaw []byte
	err := row.Scan(
		&tc.ID, &tc.UserID, &tc.AssistantID, &tc.RunID, &tc.Epoch, &tc.StepNo,
		&tc.ProviderCallID, &tc.ToolName, &argsRaw, &tc.Status, &tc.ReviewDecision,
		&tc.ReviewReason, &tc.OutputContent, &tc.SentMessageID, &tc.DurationMS,
		&tc.StartedAt, &tc.FinishedAt, &tc.ParentToolCallID, &tc.ProgramCallIndex, &assetsRaw,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return agent.ToolCallRecord{}, domain.ErrNotFound
	}
	if err != nil {
		return agent.ToolCallRecord{}, err
	}
	tc.Arguments = json.RawMessage(argsRaw)
	if err := json.Unmarshal(assetsRaw, &tc.InspectAssets); err != nil {
		return agent.ToolCallRecord{}, err
	}
	return tc, nil
}
