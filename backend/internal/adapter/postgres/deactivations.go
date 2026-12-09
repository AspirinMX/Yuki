package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/pkg/id"
)

func (r *ChatRepository) PendingDeactivations(ctx context.Context, limit int) ([]chat.Deactivation, error) {
	rows, err := r.db.Pool.Query(ctx, `
	  SELECT kind, resource_id, user_id, external_id FROM resource_deactivations
	  WHERE completed_at IS NULL AND next_attempt_at <= now()
	  ORDER BY next_attempt_at, resource_id
	  LIMIT $1
	 `, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chat.Deactivation
	for rows.Next() {
		var job chat.Deactivation
		if err := rows.Scan(&job.Kind, &job.ResourceID, &job.UserID, &job.ExternalID); err != nil {
			return nil, err
		}
		out = append(out, job)
	}
	return out, rows.Err()
}

func (r *ChatRepository) FinishDeactivationAttempt(ctx context.Context, job chat.Deactivation, done bool) error {
	_, err := r.db.Pool.Exec(ctx, `
	  UPDATE resource_deactivations
	  SET completed_at = CASE WHEN $3 THEN now() END, next_attempt_at = now() + interval '1 minute'
	  WHERE kind = $1 AND resource_id = $2 AND completed_at IS NULL
	 `, job.Kind, job.ResourceID, done)
	return err
}

// insertMemoryTombstones publishes assistant-wide L2/L3 tombstones so index
// documents cannot remain searchable after soft deletion.
func insertMemoryTombstones(ctx context.Context, tx pgx.Tx, userID, assistantID uuid.UUID, deletedAt time.Time) error {
	_, err := tx.Exec(ctx, `
	  WITH targets AS (
	   SELECT gen_random_uuid() AS event_id, id
	   FROM episodic_memories
	   WHERE user_id = $1 AND assistant_id = $2 AND deleted_at = $3::timestamptz
	  )
	  INSERT INTO memory_outbox_events (id, user_id, routing_key, event_type, aggregate_type, aggregate_id, payload)
	  SELECT event_id, $1, $1::uuid::text, $4, 'episodic', id,
	         jsonb_build_object('event_id', event_id, 'id', id, 'user_id', $1::uuid, 'assistant_id', $2::uuid,
	                            'event_type', $4, 'created_at', $3::timestamptz, 'updated_at', $3::timestamptz)
	  FROM targets
	 `, userID, assistantID, deletedAt, search.EventEpisodicDelete)
	if err != nil {
		return err
	}
	for _, evt := range []string{search.EventSummaryDelete, search.EventContextDelete} {
		eventID := id.New()
		event := search.OutboxEvent{
			EventID: eventID, EventType: evt, ID: assistantID,
			UserID: userID, AssistantID: assistantID, IsActive: false,
			CreatedAt: deletedAt, UpdatedAt: deletedAt,
		}
		aggType := "assistant_summary"
		if evt == search.EventContextDelete {
			aggType = "assistant_context"
		}
		if err := insertOutboxTx(ctx, tx, aggType, event); err != nil {
			return err
		}
	}
	return nil
}
