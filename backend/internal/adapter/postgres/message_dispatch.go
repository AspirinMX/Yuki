package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/chat"
)

func (r *ChatRepository) ClaimMessageDispatch(ctx context.Context) (*chat.MessageDispatch, error) {
	var job chat.MessageDispatch
	var modelConfig []byte
	err := r.db.Pool.QueryRow(ctx, `
		WITH claimed AS (
			SELECT message_id
			FROM user_message_dispatches
			WHERE next_attempt_at <= now()
			ORDER BY next_attempt_at, message_id
			LIMIT 1 FOR UPDATE SKIP LOCKED
		)
		UPDATE user_message_dispatches d
		SET next_attempt_at = now() + interval '15 seconds'
		FROM claimed c, messages m, assistants a
		WHERE d.message_id = c.message_id AND m.id = d.message_id AND a.id = d.assistant_id
		RETURNING m.id, m.user_id, m.assistant_id, m.seq, a.model_config
	`).Scan(&job.MessageID, &job.UserID, &job.AssistantID, &job.Seq, &modelConfig)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var config chat.ModelConfig
	_ = json.Unmarshal(modelConfig, &config)
	job.CoalesceMS = config.CoalesceMS
	return &job, nil
}

func (r *ChatRepository) CompleteMessageDispatch(ctx context.Context, messageID uuid.UUID) error {
	_, err := r.db.Pool.Exec(ctx, `DELETE FROM user_message_dispatches WHERE message_id = $1`, messageID)
	return err
}

func (r *ChatRepository) ListPendingUserMessages(ctx context.Context, userID, assistantID uuid.UUID, seqs []int64) ([]chat.Message, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT m.id, m.user_id, m.assistant_id, m.seq, m.client_msg_id, m.role, m.sender_type,
		       m.run_id, m.tool_call_id, m.content_text, m.parts, m.reply_to_seq, m.metadata, m.created_at, m.updated_at
		FROM messages m
		JOIN assistants a ON a.id = m.assistant_id AND a.deleted_at IS NULL
		WHERE m.user_id = $1 AND m.assistant_id = $2 AND m.seq = ANY($3) AND m.role = 'user'
		  AND NOT EXISTS (
		      SELECT 1 FROM context_items ci WHERE ci.ref_message_id = m.id AND ci.item_type = 'user_message'
		  )
		ORDER BY m.seq
	`, userID, assistantID, seqs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var messages []chat.Message
	for rows.Next() {
		message, err := r.scanMessage(rows)
		if err != nil {
			return nil, err
		}
		messages = append(messages, message)
	}
	return messages, rows.Err()
}
