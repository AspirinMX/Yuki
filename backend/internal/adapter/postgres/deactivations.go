package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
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

// Publish per-document tombstones even for records whose upsert has not reached Elasticsearch.
func insertMemoryTombstones(ctx context.Context, tx pgx.Tx, userID, assistantID uuid.UUID, docID *uuid.UUID, deletedAt time.Time) error {
	_, err := tx.Exec(ctx, `
  WITH targets AS (
   SELECT gen_random_uuid() AS event_id, id, $5::text AS event_type, 'episodic' AS aggregate_type
   FROM episodic_memories
   WHERE $3::uuid IS NULL AND user_id = $1 AND assistant_id = $2 AND deleted_at = $4::timestamptz
   UNION ALL
   SELECT gen_random_uuid(), c.id, $6::text, 'archive_chunk'
   FROM archive_chunks c JOIN archive_documents d ON d.id = c.doc_id
   WHERE d.user_id = $1 AND d.assistant_id = $2 AND ($3::uuid IS NULL OR d.id = $3)
      AND d.deleted_at = $4::timestamptz
  )
  INSERT INTO memory_outbox_events (id, user_id, routing_key, event_type, aggregate_type, aggregate_id, payload)
  SELECT event_id, $1, $1::uuid::text, event_type, aggregate_type, id,
         jsonb_build_object('event_id', event_id, 'id', id, 'user_id', $1::uuid, 'assistant_id', $2::uuid,
                            'event_type', event_type, 'created_at', $4::timestamptz, 'updated_at', $4::timestamptz)
  FROM targets
 `, userID, assistantID, docID, deletedAt, search.EventEpisodicDelete, search.EventArchiveChunkDelete)
	return err
}
