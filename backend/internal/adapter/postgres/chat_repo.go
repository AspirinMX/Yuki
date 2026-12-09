package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

// ChatRepository implements chat.Repository backed by PostgreSQL.
type ChatRepository struct {
	db *DB
}

func NewChatRepository(db *DB) *ChatRepository {
	return &ChatRepository{db: db}
}

func (r *ChatRepository) CreateAssistant(ctx context.Context, a chat.Assistant) (chat.Assistant, error) {
	mCfg, err := json.Marshal(a.ModelConfig)
	if err != nil {
		return chat.Assistant{}, err
	}
	tCfg, err := json.Marshal(a.ToolConfig)
	if err != nil {
		return chat.Assistant{}, err
	}
	return r.scanAssistant(r.db.Pool.QueryRow(ctx, `
		INSERT INTO assistants (id, user_id, name, avatar_asset_id, bio, system_prompt, model_name, model_config, tool_config, current_epoch, pinned, archived, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9::jsonb, $10, $11, $12, $13, $14)
		RETURNING id, user_id, name, avatar_asset_id, bio, system_prompt, model_name, model_config, tool_config,
		          last_seq, last_read_seq, current_epoch, core_memory_rev, pinned, archived, last_message_at, created_at, updated_at
	`, a.ID, a.UserID, a.Name, a.AvatarAssetID, a.Bio, a.SystemPrompt, a.ModelName, mCfg, tCfg, a.CurrentEpoch, a.Pinned, a.Archived, a.CreatedAt, a.UpdatedAt))
}

func (r *ChatRepository) GetAssistant(ctx context.Context, userID, assistantID uuid.UUID) (chat.Assistant, error) {
	a, err := r.scanAssistant(r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, name, avatar_asset_id, bio, system_prompt, model_name, model_config, tool_config,
		       last_seq, last_read_seq, current_epoch, core_memory_rev, pinned, archived, last_message_at, created_at, updated_at
		FROM assistants WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, assistantID, userID))
	if err != nil {
		return chat.Assistant{}, err
	}
	a.UnreadCount, _ = r.CountUnread(ctx, userID, assistantID)
	return a, nil
}

func (r *ChatRepository) ListAssistants(ctx context.Context, userID uuid.UUID, includeArchived bool) ([]chat.Assistant, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT a.id, a.user_id, a.name, a.avatar_asset_id, a.bio, a.system_prompt, a.model_name, a.model_config, a.tool_config,
		       a.last_seq, a.last_read_seq, a.current_epoch, a.core_memory_rev, a.pinned, a.archived, a.last_message_at, a.created_at, a.updated_at,
		       COALESCE((SELECT count(*) FROM messages m WHERE m.assistant_id = a.id AND a.deleted_at IS NULL AND m.seq > a.last_read_seq AND m.role <> 'user'), 0) AS unread_count
		FROM assistants a
		WHERE a.user_id = $1 AND a.deleted_at IS NULL AND ($2 OR NOT a.archived)
		ORDER BY a.pinned DESC, a.last_message_at DESC NULLS LAST, a.created_at DESC
	`, userID, includeArchived)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chat.Assistant
	for rows.Next() {
		var a chat.Assistant
		var mRaw, tRaw []byte
		if err := rows.Scan(
			&a.ID, &a.UserID, &a.Name, &a.AvatarAssetID, &a.Bio, &a.SystemPrompt, &a.ModelName, &mRaw, &tRaw,
			&a.LastSeq, &a.LastReadSeq, &a.CurrentEpoch, &a.CoreMemoryRev, &a.Pinned, &a.Archived,
			&a.LastMessageAt, &a.CreatedAt, &a.UpdatedAt, &a.UnreadCount,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(mRaw, &a.ModelConfig)
		_ = json.Unmarshal(tRaw, &a.ToolConfig)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *ChatRepository) UpdateAssistant(ctx context.Context, a chat.Assistant) (chat.Assistant, error) {
	mCfg, err := json.Marshal(a.ModelConfig)
	if err != nil {
		return chat.Assistant{}, err
	}
	tCfg, err := json.Marshal(a.ToolConfig)
	if err != nil {
		return chat.Assistant{}, err
	}
	return r.scanAssistant(r.db.Pool.QueryRow(ctx, `
		UPDATE assistants
		SET name = $3, avatar_asset_id = $4, bio = $5, system_prompt = $6, model_name = $7,
		    model_config = $8::jsonb, tool_config = $9::jsonb, pinned = $10, archived = $11, updated_at = $12
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
		RETURNING id, user_id, name, avatar_asset_id, bio, system_prompt, model_name, model_config, tool_config,
		          last_seq, last_read_seq, current_epoch, core_memory_rev, pinned, archived, last_message_at, created_at, updated_at
	`, a.ID, a.UserID, a.Name, a.AvatarAssetID, a.Bio, a.SystemPrompt, a.ModelName, mCfg, tCfg, a.Pinned, a.Archived, a.UpdatedAt))
}

// Lock the parent before writing child rows so deletion cannot race a new write.
func lockActiveAssistant(ctx context.Context, tx pgx.Tx, userID, assistantID uuid.UUID) error {
	var found uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM assistants WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL FOR UPDATE`, assistantID, userID).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func (r *ChatRepository) DeleteAssistant(ctx context.Context, userID, assistantID uuid.UUID) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		var deletedAt *time.Time
		err := tx.QueryRow(ctx, `SELECT deleted_at FROM assistants WHERE id = $1 AND user_id = $2 FOR UPDATE`, assistantID, userID).Scan(&deletedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil || deletedAt != nil {
			return err
		}
		now := time.Now().UTC()
		if _, err := tx.Exec(ctx, `UPDATE assistants SET deleted_at = $3 WHERE id = $1 AND user_id = $2`, assistantID, userID, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM user_message_dispatches WHERE assistant_id = $1`, assistantID); err != nil {
			return err
		}
		for _, statement := range []string{
			`UPDATE agent_runs SET status = 'cancelled', finished_at = $3 WHERE assistant_id = $1 AND user_id = $2 AND status = 'running'`,
			`UPDATE core_memory_sections SET deleted_at = $3 WHERE assistant_id = $1 AND user_id = $2 AND deleted_at IS NULL`,
			`UPDATE core_memory_entries SET is_deleted = TRUE, updated_at = $3 WHERE assistant_id = $1 AND user_id = $2 AND NOT is_deleted`,
			`UPDATE episodic_memories SET deleted_at = $3 WHERE assistant_id = $1 AND user_id = $2 AND deleted_at IS NULL`,
			`UPDATE context_summaries SET status = 'cancelled', updated_at = $3 WHERE assistant_id = $1 AND user_id = $2 AND status IN ('pending', 'processing', 'failed')`,
			`WITH changed AS (
       UPDATE assistant_schedules SET deleted_at = $3
       WHERE assistant_id = $1 AND user_id = $2 AND deleted_at IS NULL
       RETURNING id, user_id, temporal_schedule_id
     )
     INSERT INTO resource_deactivations (kind, resource_id, user_id, external_id)
     SELECT 'schedule', id, user_id, temporal_schedule_id FROM changed
     ON CONFLICT DO NOTHING`,
		} {
			if _, err := tx.Exec(ctx, statement, assistantID, userID, now); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO resource_deactivations (kind, resource_id, user_id) VALUES ('assistant', $1, $2)`, assistantID, userID); err != nil {
			return err
		}
		return insertMemoryTombstones(ctx, tx, userID, assistantID, now)
	})
}

func (r *ChatRepository) IncrementEpoch(ctx context.Context, userID, assistantID uuid.UUID) (int, error) {
	var epoch int
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			UPDATE assistants SET current_epoch = current_epoch + 1, updated_at = now()
			WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
			RETURNING current_epoch
		`, assistantID, userID).Scan(&epoch); err != nil {
			return err
		}
		return enqueueSummaryTx(ctx, tx, userID, assistantID, epoch-1)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, domain.ErrNotFound
	}
	return epoch, err
}

func (r *ChatRepository) CreateTemplate(ctx context.Context, tpl chat.AssistantTemplate) (chat.AssistantTemplate, error) {
	mCfg, _ := json.Marshal(tpl.DefaultModelConfig)
	tCfg, _ := json.Marshal(tpl.DefaultToolConfig)
	return r.scanTemplate(r.db.Pool.QueryRow(ctx, `
		INSERT INTO assistant_templates (id, name, avatar_url, bio, system_prompt, default_model_name, default_model_config, default_tool_config, sort_order, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8::jsonb, $9, $10, $11)
		RETURNING id, name, avatar_url, bio, system_prompt, default_model_name, default_model_config, default_tool_config, sort_order, created_at, updated_at
	`, tpl.ID, tpl.Name, tpl.AvatarURL, tpl.Bio, tpl.SystemPrompt, tpl.DefaultModelName, mCfg, tCfg, tpl.SortOrder, tpl.CreatedAt, tpl.UpdatedAt))
}

func (r *ChatRepository) GetTemplate(ctx context.Context, id uuid.UUID) (chat.AssistantTemplate, error) {
	return r.scanTemplate(r.db.Pool.QueryRow(ctx, `
		SELECT id, name, avatar_url, bio, system_prompt, default_model_name, default_model_config, default_tool_config, sort_order, created_at, updated_at
		FROM assistant_templates WHERE id = $1 AND deleted_at IS NULL
	`, id))
}

func (r *ChatRepository) ListTemplates(ctx context.Context) ([]chat.AssistantTemplate, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, name, avatar_url, bio, system_prompt, default_model_name, default_model_config, default_tool_config, sort_order, created_at, updated_at
		FROM assistant_templates WHERE deleted_at IS NULL ORDER BY sort_order ASC, created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chat.AssistantTemplate
	for rows.Next() {
		tpl, err := r.scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, tpl)
	}
	return out, rows.Err()
}

func (r *ChatRepository) UpdateTemplate(ctx context.Context, tpl chat.AssistantTemplate) (chat.AssistantTemplate, error) {
	mCfg, _ := json.Marshal(tpl.DefaultModelConfig)
	tCfg, _ := json.Marshal(tpl.DefaultToolConfig)
	return r.scanTemplate(r.db.Pool.QueryRow(ctx, `
		UPDATE assistant_templates
		SET name = $2, avatar_url = $3, bio = $4, system_prompt = $5, default_model_name = $6,
		    default_model_config = $7::jsonb, default_tool_config = $8::jsonb, sort_order = $9, updated_at = $10
		WHERE id = $1 AND deleted_at IS NULL
		RETURNING id, name, avatar_url, bio, system_prompt, default_model_name, default_model_config, default_tool_config, sort_order, created_at, updated_at
	`, tpl.ID, tpl.Name, tpl.AvatarURL, tpl.Bio, tpl.SystemPrompt, tpl.DefaultModelName, mCfg, tCfg, tpl.SortOrder, tpl.UpdatedAt))
}

func (r *ChatRepository) DeleteTemplate(ctx context.Context, id uuid.UUID) error {
	tag, err := r.db.Pool.Exec(ctx, `UPDATE assistant_templates SET deleted_at = COALESCE(deleted_at, now()) WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *ChatRepository) AppendMessage(ctx context.Context, msg chat.Message) (chat.Message, bool, error) {
	partsJSON := chat.MarshalParts(msg.Parts)
	metaJSON := msg.Metadata
	if len(metaJSON) == 0 {
		metaJSON = []byte("{}")
	}

	var out chat.Message
	var existed bool
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, msg.UserID, msg.AssistantID); err != nil {
			return err
		}
		if msg.ClientMsgID != nil && *msg.ClientMsgID != "" {
			existing, err := r.scanMessage(tx.QueryRow(ctx, `
				SELECT id, user_id, assistant_id, seq, client_msg_id, role, sender_type, run_id, tool_call_id, content_text, parts, reply_to_seq, metadata, created_at, updated_at
				FROM messages WHERE assistant_id = $1 AND user_id = $2 AND client_msg_id = $3
			`, msg.AssistantID, msg.UserID, *msg.ClientMsgID))
			if err == nil {
				out = existing
				existed = true
				return nil
			}
			if !errors.Is(err, domain.ErrNotFound) {
				return err
			}
		}

		var seq int64
		err := tx.QueryRow(ctx, `
			UPDATE assistants
			SET last_seq = last_seq + 1, last_message_at = $3, updated_at = $3
			WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
			RETURNING last_seq
		`, msg.AssistantID, msg.UserID, msg.CreatedAt).Scan(&seq)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("allocate message seq: %w", err)
		}

		inserted, err := r.scanMessage(tx.QueryRow(ctx, `
			INSERT INTO messages (id, user_id, assistant_id, seq, client_msg_id, role, sender_type, run_id, tool_call_id, content_text, parts, reply_to_seq, metadata, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12, $13::jsonb, $14, $15)
			RETURNING id, user_id, assistant_id, seq, client_msg_id, role, sender_type, run_id, tool_call_id, content_text, parts, reply_to_seq, metadata, created_at, updated_at
		`, msg.ID, msg.UserID, msg.AssistantID, seq, msg.ClientMsgID, msg.Role, msg.SenderType, msg.RunID, msg.ToolCallID, msg.ContentText, partsJSON, msg.ReplyToSeq, metaJSON, msg.CreatedAt, msg.UpdatedAt))
		if err != nil {
			return fmt.Errorf("insert message: %w", err)
		}
		if msg.Role == chat.RoleUser {
			if _, err := tx.Exec(ctx, `
				INSERT INTO user_message_dispatches (message_id, assistant_id) VALUES ($1, $2)
			`, inserted.ID, inserted.AssistantID); err != nil {
				return fmt.Errorf("queue user message dispatch: %w", err)
			}
		}
		out = inserted
		return nil
	})
	return out, existed, err
}

func (r *ChatRepository) ListMessages(ctx context.Context, userID, assistantID uuid.UUID, beforeSeq, afterSeq *int64, limit int) ([]chat.Message, error) {
	var rows pgx.Rows
	var err error
	switch {
	case afterSeq != nil:
		rows, err = r.db.Pool.Query(ctx, `
			SELECT id, user_id, assistant_id, seq, client_msg_id, role, sender_type, run_id, tool_call_id, content_text, parts, reply_to_seq, metadata, created_at, updated_at
			FROM messages
			WHERE user_id = $1 AND assistant_id = $2 AND EXISTS (SELECT 1 FROM assistants WHERE id = $2 AND deleted_at IS NULL) AND seq > $3
			ORDER BY seq ASC LIMIT $4
		`, userID, assistantID, *afterSeq, limit)
	case beforeSeq != nil:
		rows, err = r.db.Pool.Query(ctx, `
			SELECT id, user_id, assistant_id, seq, client_msg_id, role, sender_type, run_id, tool_call_id, content_text, parts, reply_to_seq, metadata, created_at, updated_at
			FROM (
				SELECT * FROM messages
				WHERE user_id = $1 AND assistant_id = $2 AND EXISTS (SELECT 1 FROM assistants WHERE id = $2 AND deleted_at IS NULL) AND seq < $3
				ORDER BY seq DESC LIMIT $4
			) sub ORDER BY seq ASC
		`, userID, assistantID, *beforeSeq, limit)
	default:
		rows, err = r.db.Pool.Query(ctx, `
			SELECT id, user_id, assistant_id, seq, client_msg_id, role, sender_type, run_id, tool_call_id, content_text, parts, reply_to_seq, metadata, created_at, updated_at
			FROM (
				SELECT * FROM messages
				WHERE user_id = $1 AND assistant_id = $2 AND EXISTS (SELECT 1 FROM assistants WHERE id = $2 AND deleted_at IS NULL)
				ORDER BY seq DESC LIMIT $3
			) sub ORDER BY seq ASC
		`, userID, assistantID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chat.Message
	for rows.Next() {
		m, err := r.scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *ChatRepository) ListMessagesRange(ctx context.Context, userID, assistantID uuid.UUID, fromSeq, toSeq int64, limit int) ([]chat.Message, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, seq, client_msg_id, role, sender_type, run_id, tool_call_id, content_text, parts, reply_to_seq, metadata, created_at, updated_at
		FROM messages
		WHERE user_id = $1 AND assistant_id = $2 AND EXISTS (SELECT 1 FROM assistants WHERE id = $2 AND deleted_at IS NULL) AND seq >= $3 AND seq <= $4
		ORDER BY seq ASC LIMIT $5
	`, userID, assistantID, fromSeq, toSeq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chat.Message
	for rows.Next() {
		m, err := r.scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *ChatRepository) GetLatestMessagesByAssistants(ctx context.Context, userID uuid.UUID, assistantIDs []uuid.UUID) (map[uuid.UUID]chat.Message, error) {
	out := make(map[uuid.UUID]chat.Message)
	if len(assistantIDs) == 0 {
		return out, nil
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT m.id, m.user_id, m.assistant_id, m.seq, m.client_msg_id, m.role, m.sender_type,
		       m.run_id, m.tool_call_id, m.content_text, m.parts, m.reply_to_seq, m.metadata, m.created_at, m.updated_at
		FROM assistants a
		CROSS JOIN LATERAL (
			SELECT * FROM messages
			WHERE user_id = $1 AND assistant_id = a.id
			ORDER BY seq DESC LIMIT 1
		) m
		WHERE a.user_id = $1 AND a.id = ANY($2) AND a.deleted_at IS NULL
	`, userID, assistantIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		m, err := r.scanMessage(rows)
		if err != nil {
			return nil, err
		}
		out[m.AssistantID] = m
	}
	return out, rows.Err()
}

func (r *ChatRepository) MarkRead(ctx context.Context, userID, assistantID uuid.UUID, lastReadSeq int64) (int64, int64, error) {
	var newRead int64
	err := r.db.Pool.QueryRow(ctx, `
		UPDATE assistants
		SET last_read_seq = LEAST(last_seq, GREATEST(last_read_seq, $3)), updated_at = now()
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
		RETURNING last_read_seq
	`, assistantID, userID, lastReadSeq).Scan(&newRead)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, domain.ErrNotFound
	}
	if err != nil {
		return 0, 0, err
	}
	unread, err := r.CountUnread(ctx, userID, assistantID)
	return newRead, unread, err
}

func (r *ChatRepository) CountUnread(ctx context.Context, userID, assistantID uuid.UUID) (int64, error) {
	var cnt int64
	err := r.db.Pool.QueryRow(ctx, `
		SELECT count(*)
		FROM messages m
		JOIN assistants a ON a.id = m.assistant_id
		WHERE m.user_id = $1 AND m.assistant_id = $2 AND a.deleted_at IS NULL AND m.seq > a.last_read_seq AND m.role <> 'user'
	`, userID, assistantID).Scan(&cnt)
	return cnt, err
}

func (r *ChatRepository) CreateSchedule(ctx context.Context, s chat.AssistantSchedule) (chat.AssistantSchedule, error) {
	var out chat.AssistantSchedule
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, s.UserID, s.AssistantID); err != nil {
			return err
		}
		var err error
		out, err = r.scanSchedule(tx.QueryRow(ctx, `
		INSERT INTO assistant_schedules (id, user_id, assistant_id, temporal_schedule_id, name, schedule_type, cron_expr, interval_minutes, run_at, timezone, prompt_payload, enabled, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, $9, $10, $11, $12, $13, $14)
		RETURNING id, user_id, assistant_id, temporal_schedule_id, name, schedule_type, COALESCE(cron_expr, ''), interval_minutes, run_at, timezone, prompt_payload, enabled, last_triggered_at, created_at, updated_at
	`, s.ID, s.UserID, s.AssistantID, s.TemporalScheduleID, s.Name, s.ScheduleType, s.CronExpr, s.IntervalMinutes, s.RunAt, s.Timezone, s.PromptPayload, s.Enabled, s.CreatedAt, s.UpdatedAt))
		return err
	})
	return out, err
}

func (r *ChatRepository) GetSchedule(ctx context.Context, userID, scheduleID uuid.UUID) (chat.AssistantSchedule, error) {
	return r.scanSchedule(r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, assistant_id, temporal_schedule_id, name, schedule_type, COALESCE(cron_expr, ''), interval_minutes, run_at, timezone, prompt_payload, enabled, last_triggered_at, created_at, updated_at
		FROM assistant_schedules WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, scheduleID, userID))
}

func (r *ChatRepository) ListSchedules(ctx context.Context, userID, assistantID uuid.UUID) ([]chat.AssistantSchedule, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, temporal_schedule_id, name, schedule_type, COALESCE(cron_expr, ''), interval_minutes, run_at, timezone, prompt_payload, enabled, last_triggered_at, created_at, updated_at
		FROM assistant_schedules WHERE user_id = $1 AND deleted_at IS NULL AND assistant_id = $2
		ORDER BY created_at DESC
	`, userID, assistantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chat.AssistantSchedule
	for rows.Next() {
		s, err := r.scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *ChatRepository) ListUserSchedules(ctx context.Context, userID uuid.UUID) ([]chat.AssistantSchedule, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, temporal_schedule_id, name, schedule_type, COALESCE(cron_expr, ''), interval_minutes, run_at, timezone, prompt_payload, enabled, last_triggered_at, created_at, updated_at
		FROM assistant_schedules WHERE user_id = $1 AND deleted_at IS NULL
		ORDER BY enabled DESC, created_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]chat.AssistantSchedule, 0)
	for rows.Next() {
		s, err := r.scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *ChatRepository) UpdateSchedule(ctx context.Context, s chat.AssistantSchedule) (chat.AssistantSchedule, error) {
	return r.scanSchedule(r.db.Pool.QueryRow(ctx, `
		UPDATE assistant_schedules
		SET name = $3, cron_expr = NULLIF($4, ''), interval_minutes = $5, run_at = $6, timezone = $7, prompt_payload = $8, enabled = $9, updated_at = $10
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
		RETURNING id, user_id, assistant_id, temporal_schedule_id, name, schedule_type, COALESCE(cron_expr, ''), interval_minutes, run_at, timezone, prompt_payload, enabled, last_triggered_at, created_at, updated_at
	`, s.ID, s.UserID, s.Name, s.CronExpr, s.IntervalMinutes, s.RunAt, s.Timezone, s.PromptPayload, s.Enabled, s.UpdatedAt))
}

func (r *ChatRepository) DeleteSchedule(ctx context.Context, userID, scheduleID uuid.UUID) error {
	tag, err := r.db.Pool.Exec(ctx, `
  WITH changed AS (
   UPDATE assistant_schedules SET deleted_at = COALESCE(deleted_at, now())
   WHERE id = $1 AND user_id = $2
   RETURNING id, user_id, temporal_schedule_id
  )
  INSERT INTO resource_deactivations (kind, resource_id, user_id, external_id)
  SELECT 'schedule', id, user_id, temporal_schedule_id FROM changed
  ON CONFLICT (kind, resource_id) DO UPDATE SET resource_id = EXCLUDED.resource_id
 `, scheduleID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *ChatRepository) WithActiveSchedule(ctx context.Context, userID, scheduleID uuid.UUID, fn func(chat.AssistantSchedule) error) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		sched, err := r.scanSchedule(tx.QueryRow(ctx, `
   SELECT id, user_id, assistant_id, temporal_schedule_id, name, schedule_type, COALESCE(cron_expr, ''),
          interval_minutes, run_at, timezone, prompt_payload, enabled, last_triggered_at, created_at, updated_at
   FROM assistant_schedules
   WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
   FOR UPDATE
  `, scheduleID, userID))
		if err != nil {
			return err
		}
		return fn(sched)
	})
}

func (r *ChatRepository) MarkScheduleTriggered(ctx context.Context, scheduleID uuid.UUID) error {
	tag, err := r.db.Pool.Exec(ctx, `
  UPDATE assistant_schedules
  SET last_triggered_at = now(),
      enabled = CASE WHEN schedule_type = 'once' THEN FALSE ELSE enabled END,
      updated_at = now()
  WHERE id = $1 AND deleted_at IS NULL
 `, scheduleID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *ChatRepository) scanAssistant(row rowScanner) (chat.Assistant, error) {
	var a chat.Assistant
	var mRaw, tRaw []byte
	err := row.Scan(
		&a.ID, &a.UserID, &a.Name, &a.AvatarAssetID, &a.Bio, &a.SystemPrompt, &a.ModelName, &mRaw, &tRaw,
		&a.LastSeq, &a.LastReadSeq, &a.CurrentEpoch, &a.CoreMemoryRev, &a.Pinned, &a.Archived,
		&a.LastMessageAt, &a.CreatedAt, &a.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.Assistant{}, domain.ErrNotFound
	}
	if err != nil {
		return chat.Assistant{}, err
	}
	_ = json.Unmarshal(mRaw, &a.ModelConfig)
	_ = json.Unmarshal(tRaw, &a.ToolConfig)
	return a, nil
}

func (r *ChatRepository) scanTemplate(row rowScanner) (chat.AssistantTemplate, error) {
	var t chat.AssistantTemplate
	var mRaw, tRaw []byte
	err := row.Scan(&t.ID, &t.Name, &t.AvatarURL, &t.Bio, &t.SystemPrompt, &t.DefaultModelName, &mRaw, &tRaw, &t.SortOrder, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.AssistantTemplate{}, domain.ErrNotFound
	}
	if err != nil {
		return chat.AssistantTemplate{}, err
	}
	_ = json.Unmarshal(mRaw, &t.DefaultModelConfig)
	_ = json.Unmarshal(tRaw, &t.DefaultToolConfig)
	return t, nil
}

func (r *ChatRepository) scanMessage(row rowScanner) (chat.Message, error) {
	var m chat.Message
	var partsRaw, metaRaw []byte
	err := row.Scan(
		&m.ID, &m.UserID, &m.AssistantID, &m.Seq, &m.ClientMsgID, &m.Role, &m.SenderType,
		&m.RunID, &m.ToolCallID, &m.ContentText, &partsRaw, &m.ReplyToSeq, &metaRaw,
		&m.CreatedAt, &m.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.Message{}, domain.ErrNotFound
	}
	if err != nil {
		return chat.Message{}, err
	}
	_ = json.Unmarshal(partsRaw, &m.Parts)
	m.Metadata = json.RawMessage(metaRaw)
	return m, nil
}

func (r *ChatRepository) scanSchedule(row rowScanner) (chat.AssistantSchedule, error) {
	var s chat.AssistantSchedule
	err := row.Scan(
		&s.ID, &s.UserID, &s.AssistantID, &s.TemporalScheduleID, &s.Name, &s.ScheduleType,
		&s.CronExpr, &s.IntervalMinutes, &s.RunAt, &s.Timezone, &s.PromptPayload, &s.Enabled, &s.LastTriggeredAt,
		&s.CreatedAt, &s.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return chat.AssistantSchedule{}, domain.ErrNotFound
	}
	return s, err
}
