package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

// EpisodicRepository implements episodic.Repository backed by PostgreSQL with atomic Outbox emission.
type EpisodicRepository struct {
	db *DB
}

func NewEpisodicRepository(db *DB) *EpisodicRepository {
	return &EpisodicRepository{db: db}
}

func insertOutboxTx(ctx context.Context, tx pgx.Tx, aggType string, ev search.OutboxEvent) error {
	payload, err := json.Marshal(ev)
	if err != nil {
		return fmt.Errorf("marshal outbox event: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO memory_outbox_events (id, user_id, routing_key, topic_suffix, event_type, aggregate_type, aggregate_id, payload)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, ev.EventID, ev.UserID, ev.UserID.String(), search.DefaultTopicSuffix, ev.EventType, aggType, ev.ID, payload)
	return err
}

func (r *EpisodicRepository) CreateWithOutbox(ctx context.Context, mem episodic.Memory, ev search.OutboxEvent) (episodic.Memory, error) {
	var out episodic.Memory
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, mem.UserID, mem.AssistantID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO episodic_memories (
				id, user_id, assistant_id, scope, content, tags, event_at, valid_from,
				source_run_id, source_seq_start, source_seq_end, created_at, updated_at
			)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
			RETURNING id, user_id, assistant_id, scope, content, tags, event_at, valid_from, valid_to,
			          superseded_by, source_run_id, source_seq_start, source_seq_end, created_at, updated_at
		`, mem.ID, mem.UserID, mem.AssistantID, mem.Scope, mem.Content, mem.Tags, mem.EventAt, mem.ValidFrom,
			mem.SourceRunID, mem.SourceSeqStart, mem.SourceSeqEnd, mem.CreatedAt, mem.UpdatedAt).
			Scan(&out.ID, &out.UserID, &out.AssistantID, &out.Scope, &out.Content, &out.Tags, &out.EventAt,
				&out.ValidFrom, &out.ValidTo, &out.SupersededBy, &out.SourceRunID, &out.SourceSeqStart,
				&out.SourceSeqEnd, &out.CreatedAt, &out.UpdatedAt)
		if err != nil {
			return err
		}
		return insertOutboxTx(ctx, tx, "episodic", ev)
	})
	return out, err
}

func (r *EpisodicRepository) SupersedeWithOutbox(ctx context.Context, oldID uuid.UUID, newMem episodic.Memory, oldPatch, newUpsert search.OutboxEvent) (episodic.Memory, error) {
	var out episodic.Memory
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, newMem.UserID, newMem.AssistantID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO episodic_memories (
				id, user_id, assistant_id, scope, content, tags, event_at, valid_from,
				source_run_id, source_seq_start, source_seq_end, created_at, updated_at
			)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
			RETURNING id, user_id, assistant_id, scope, content, tags, event_at, valid_from, valid_to,
			          superseded_by, source_run_id, source_seq_start, source_seq_end, created_at, updated_at
		`, newMem.ID, newMem.UserID, newMem.AssistantID, newMem.Scope, newMem.Content, newMem.Tags, newMem.EventAt, newMem.ValidFrom,
			newMem.SourceRunID, newMem.SourceSeqStart, newMem.SourceSeqEnd, newMem.CreatedAt, newMem.UpdatedAt).
			Scan(&out.ID, &out.UserID, &out.AssistantID, &out.Scope, &out.Content, &out.Tags, &out.EventAt,
				&out.ValidFrom, &out.ValidTo, &out.SupersededBy, &out.SourceRunID, &out.SourceSeqStart,
				&out.SourceSeqEnd, &out.CreatedAt, &out.UpdatedAt)
		if err != nil {
			return err
		}

		tag, err := tx.Exec(ctx, `
			UPDATE episodic_memories
			SET valid_to = $3, superseded_by = $4, updated_at = $3
			WHERE id = $1 AND user_id = $2 AND valid_to IS NULL AND deleted_at IS NULL
		`, oldID, newMem.UserID, oldPatch.ValidTo, out.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			if err := insertOutboxTx(ctx, tx, "episodic", oldPatch); err != nil {
				return err
			}
		}
		return insertOutboxTx(ctx, tx, "episodic", newUpsert)
	})
	return out, err
}

func (r *EpisodicRepository) UpdateWithOutbox(ctx context.Context, userID, assistantID, memoryID uuid.UUID, content *string, tags []string, hasTags bool, updatedAt time.Time, ev search.OutboxEvent) (episodic.Memory, error) {
	var out episodic.Memory
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, userID, assistantID); err != nil {
			return err
		}
		var tagParam []string
		if hasTags {
			tagParam = tags
		}
		err := tx.QueryRow(ctx, `
			UPDATE episodic_memories
			SET content = COALESCE($4, content),
			    tags = CASE WHEN $5::bool THEN $6::text[] ELSE tags END,
			    updated_at = $7
			WHERE id = $1 AND user_id = $2 AND assistant_id = $3 AND deleted_at IS NULL
			RETURNING id, user_id, assistant_id, scope, content, tags, event_at, valid_from, valid_to,
			          superseded_by, source_run_id, source_seq_start, source_seq_end, created_at, updated_at
		`, memoryID, userID, assistantID, content, hasTags, tagParam, updatedAt).
			Scan(&out.ID, &out.UserID, &out.AssistantID, &out.Scope, &out.Content, &out.Tags, &out.EventAt,
				&out.ValidFrom, &out.ValidTo, &out.SupersededBy, &out.SourceRunID, &out.SourceSeqStart,
				&out.SourceSeqEnd, &out.CreatedAt, &out.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		vf := out.ValidFrom
		ev.Scope = out.Scope
		ev.Content = out.Content
		ev.Tags = out.Tags
		ev.IsActive = out.IsActive()
		ev.EventAt = out.EventAt
		ev.ValidFrom = &vf
		ev.ValidTo = out.ValidTo
		ev.SupersededBy = out.SupersededBy
		ev.SeqStart = out.SourceSeqStart
		ev.SeqEnd = out.SourceSeqEnd
		ev.CreatedAt = out.CreatedAt
		ev.UpdatedAt = out.UpdatedAt
		return insertOutboxTx(ctx, tx, "episodic", ev)
	})
	return out, err
}

func (r *EpisodicRepository) InvalidateWithOutbox(ctx context.Context, userID, assistantID, memoryID uuid.UUID, validTo time.Time, ev search.OutboxEvent) (episodic.Memory, error) {
	var out episodic.Memory
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, userID, assistantID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			UPDATE episodic_memories
			SET valid_to = $4, updated_at = $4
			WHERE id = $1 AND user_id = $2 AND assistant_id = $3 AND deleted_at IS NULL
			RETURNING id, user_id, assistant_id, scope, content, tags, event_at, valid_from, valid_to,
			          superseded_by, source_run_id, source_seq_start, source_seq_end, created_at, updated_at
		`, memoryID, userID, assistantID, validTo).
			Scan(&out.ID, &out.UserID, &out.AssistantID, &out.Scope, &out.Content, &out.Tags, &out.EventAt,
				&out.ValidFrom, &out.ValidTo, &out.SupersededBy, &out.SourceRunID, &out.SourceSeqStart,
				&out.SourceSeqEnd, &out.CreatedAt, &out.UpdatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		return insertOutboxTx(ctx, tx, "episodic", ev)
	})
	return out, err
}

func (r *EpisodicRepository) DeleteWithOutbox(ctx context.Context, userID, assistantID, memoryID uuid.UUID, ev search.OutboxEvent) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE episodic_memories SET deleted_at = $4
			WHERE id = $1 AND user_id = $2 AND assistant_id = $3 AND deleted_at IS NULL
		`, memoryID, userID, assistantID, ev.UpdatedAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM episodic_memories WHERE id = $1 AND user_id = $2 AND assistant_id = $3)`, memoryID, userID, assistantID).Scan(&exists)
			if err != nil {
				return err
			}
			if !exists {
				return domain.ErrNotFound
			}
			return nil
		}
		return insertOutboxTx(ctx, tx, "episodic", ev)
	})
}

func (r *EpisodicRepository) GetByIDs(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) ([]episodic.Memory, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, scope, content, tags, event_at, valid_from, valid_to,
		       superseded_by, source_run_id, source_seq_start, source_seq_end, created_at, updated_at
		FROM episodic_memories
		WHERE user_id = $1 AND deleted_at IS NULL AND id = ANY($2)
	`, userID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEpisodicRows(rows)
}

func (r *EpisodicRepository) List(ctx context.Context, f episodic.ListFilter) ([]episodic.Memory, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, scope, content, tags, event_at, valid_from, valid_to,
		       superseded_by, source_run_id, source_seq_start, source_seq_end, created_at, updated_at
		FROM episodic_memories
		WHERE user_id = $1 AND deleted_at IS NULL
		  AND (
		      ($2 = '' AND (assistant_id = $3 OR scope = 'global_personal'))
		      OR ($2 = 'assistant' AND scope = 'assistant' AND assistant_id = $3)
		      OR ($2 = 'global_personal' AND scope = 'global_personal')
		  )
		  AND ($4::bool OR valid_to IS NULL)
		  AND ($5 = '' OR $5 = ANY(tags))
		ORDER BY created_at DESC
		LIMIT $6 OFFSET $7
	`, f.UserID, f.Scope, f.AssistantID, f.IncludeHistorical, f.Tag, f.Limit, f.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEpisodicRows(rows)
}

func (r *EpisodicRepository) ListTopTags(ctx context.Context, userID, assistantID uuid.UUID, limit int) ([]episodic.TagCount, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT t AS tag, COUNT(*)::int AS cnt
		FROM episodic_memories, unnest(tags) AS t
		WHERE user_id = $1 AND deleted_at IS NULL AND (assistant_id = $2 OR scope = 'global_personal') AND valid_to IS NULL
		GROUP BY t
		ORDER BY cnt DESC, t ASC
		LIMIT $3
	`, userID, assistantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []episodic.TagCount
	for rows.Next() {
		var tc episodic.TagCount
		if err := rows.Scan(&tc.Tag, &tc.Count); err != nil {
			return nil, err
		}
		out = append(out, tc)
	}
	return out, rows.Err()
}

func (r *EpisodicRepository) FallbackSearch(ctx context.Context, in episodic.SearchInput) ([]episodic.Memory, error) {
	pattern := "%" + in.Query + "%"
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, scope, content, tags, event_at, valid_from, valid_to,
		       superseded_by, source_run_id, source_seq_start, source_seq_end, created_at, updated_at
		FROM episodic_memories
		WHERE user_id = $1 AND deleted_at IS NULL
		  AND (assistant_id = $2 OR scope = 'global_personal')
		  AND ($3::bool OR valid_to IS NULL)
		  AND (content ILIKE $4 OR array_to_string(tags, ' ') ILIKE $4)
		ORDER BY updated_at DESC
		LIMIT $5
	`, in.UserID, in.AssistantID, in.IncludeHistorical, pattern, in.TopK)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEpisodicRows(rows)
}

// ScanAllForReindex streams episodic memories as OutboxEvents for `cmd/pipeline --reindex`.
func (r *EpisodicRepository) ScanAllForReindex(ctx context.Context, userID *uuid.UUID, batchSize int, emit func([]search.OutboxEvent) error) error {
	if batchSize <= 0 {
		batchSize = 64
	}
	var (
		rows pgx.Rows
		err  error
	)
	if userID != nil {
		rows, err = r.db.Pool.Query(ctx, `
			SELECT id, user_id, assistant_id, scope, content, tags, event_at, valid_from, valid_to,
			       superseded_by, source_run_id, source_seq_start, source_seq_end, created_at, updated_at
			FROM episodic_memories WHERE user_id = $1 AND deleted_at IS NULL ORDER BY created_at ASC
		`, *userID)
	} else {
		rows, err = r.db.Pool.Query(ctx, `
			SELECT id, user_id, assistant_id, scope, content, tags, event_at, valid_from, valid_to,
			       superseded_by, source_run_id, source_seq_start, source_seq_end, created_at, updated_at
			FROM episodic_memories WHERE deleted_at IS NULL ORDER BY user_id, created_at ASC
		`)
	}
	if err != nil {
		return err
	}
	defer rows.Close()

	batch := make([]search.OutboxEvent, 0, batchSize)
	for rows.Next() {
		var m episodic.Memory
		if err := rows.Scan(&m.ID, &m.UserID, &m.AssistantID, &m.Scope, &m.Content, &m.Tags, &m.EventAt,
			&m.ValidFrom, &m.ValidTo, &m.SupersededBy, &m.SourceRunID, &m.SourceSeqStart,
			&m.SourceSeqEnd, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return err
		}
		vf := m.ValidFrom
		batch = append(batch, search.OutboxEvent{
			EventID:      uuid.New(),
			EventType:    search.EventEpisodicUpsert,
			ID:           m.ID,
			UserID:       m.UserID,
			AssistantID:  m.AssistantID,
			Scope:        m.Scope,
			Content:      m.Content,
			Tags:         m.Tags,
			IsActive:     m.IsActive(),
			EventAt:      m.EventAt,
			ValidFrom:    &vf,
			ValidTo:      m.ValidTo,
			SupersededBy: m.SupersededBy,
			SeqStart:     m.SourceSeqStart,
			SeqEnd:       m.SourceSeqEnd,
			CreatedAt:    m.CreatedAt,
			UpdatedAt:    m.UpdatedAt,
		})
		if len(batch) >= batchSize {
			if err := emit(batch); err != nil {
				return err
			}
			batch = batch[:0]
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(batch) > 0 {
		return emit(batch)
	}
	return nil
}

func scanEpisodicRows(rows pgx.Rows) ([]episodic.Memory, error) {
	out := make([]episodic.Memory, 0)
	for rows.Next() {
		var m episodic.Memory
		if err := rows.Scan(&m.ID, &m.UserID, &m.AssistantID, &m.Scope, &m.Content, &m.Tags, &m.EventAt,
			&m.ValidFrom, &m.ValidTo, &m.SupersededBy, &m.SourceRunID, &m.SourceSeqStart,
			&m.SourceSeqEnd, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
