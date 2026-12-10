package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
	"github.com/AspirinMX/yuki/internal/core/memory/summary"
)

// SummaryRepository persists L3 summaries, chunks, coverage, and index outbox events.
type SummaryRepository struct {
	db *DB
}

func NewSummaryRepository(db *DB) *SummaryRepository {
	return &SummaryRepository{db: db}
}

const summarySelect = `s.id, s.user_id, s.assistant_id, s.epoch, s.from_item_id, s.to_item_id,
	s.from_seq, s.to_seq, s.time_from, s.time_to, s.status, s.attempts, s.summary_md, s.summary_text,
	s.lang, s.source_tokens, s.summary_tokens, s.model, s.error_message, s.created_at, s.updated_at,
	s.started_at, s.finished_at, s.indexed_at`

const chunkSelect = `c.id, c.summary_id, c.user_id, c.assistant_id, s.epoch, c.chunk_index,
	c.heading_path, c.content_md, c.content_text, c.token_count, s.time_from, s.time_to, s.lang, c.created_at`

func scanSummary(scanner rowScanner) (summary.Summary, error) {
	var s summary.Summary
	err := scanner.Scan(
		&s.ID, &s.UserID, &s.AssistantID, &s.Epoch, &s.FromItemID, &s.ToItemID,
		&s.FromSeq, &s.ToSeq, &s.TimeFrom, &s.TimeTo, &s.Status, &s.Attempts, &s.SummaryMD, &s.SummaryText,
		&s.Lang, &s.SourceTokens, &s.SummaryTokens, &s.Model, &s.ErrorMessage, &s.CreatedAt, &s.UpdatedAt,
		&s.StartedAt, &s.FinishedAt, &s.IndexedAt,
	)
	return s, err
}

func scanChunk(scanner rowScanner) (summary.Chunk, error) {
	var c summary.Chunk
	err := scanner.Scan(
		&c.ID, &c.SummaryID, &c.UserID, &c.AssistantID, &c.Epoch, &c.ChunkIndex,
		&c.HeadingPath, &c.ContentMD, &c.ContentText, &c.TokenCount, &c.TimeFrom, &c.TimeTo, &c.Lang, &c.CreatedAt,
	)
	return c, err
}

// enqueueSummaryTx records one closed epoch as pending. The background PG
// summary worker pool claims pending rows via FOR UPDATE SKIP LOCKED.
func enqueueSummaryTx(ctx context.Context, tx pgx.Tx, userID, assistantID uuid.UUID, epoch int) error {
	_, err := tx.Exec(ctx, `
		WITH src AS (
			SELECT ci.id, ci.created_at, m.seq
			FROM context_items ci
			LEFT JOIN messages m ON m.id = ci.ref_message_id AND m.user_id = ci.user_id AND m.assistant_id = ci.assistant_id
			WHERE ci.user_id = $1 AND ci.assistant_id = $2 AND ci.epoch = $3
		), agg AS (
			SELECT min(id) AS from_item_id, max(id) AS to_item_id,
			       min(seq) AS from_seq, max(seq) AS to_seq,
			       min(created_at) AS time_from, max(created_at) AS time_to,
			       count(*) AS n
			FROM src
		)
		INSERT INTO context_summaries (
			id, user_id, assistant_id, epoch, from_item_id, to_item_id, from_seq, to_seq,
			time_from, time_to, status, created_at, updated_at
		)
		SELECT gen_random_uuid(), $1, $2, $3, agg.from_item_id, agg.to_item_id, agg.from_seq, agg.to_seq,
		       agg.time_from, agg.time_to, 'pending', now(), now()
		FROM agg WHERE agg.n > 0
		ON CONFLICT (assistant_id, epoch) DO NOTHING
	`, userID, assistantID, epoch)
	return err
}

func (r *SummaryRepository) Get(ctx context.Context, userID, assistantID uuid.UUID, epoch int) (summary.Summary, error) {
	row := r.db.Pool.QueryRow(ctx, `
		SELECT `+summarySelect+`
		FROM context_summaries s
		JOIN assistants a ON a.id = s.assistant_id AND a.deleted_at IS NULL
		WHERE s.user_id = $1 AND s.assistant_id = $2 AND s.epoch = $3
	`, userID, assistantID, epoch)
	s, err := scanSummary(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return summary.Summary{}, domain.ErrNotFound
	}
	return s, err
}

func (r *SummaryRepository) GetByID(ctx context.Context, userID, summaryID uuid.UUID) (summary.Summary, error) {
	row := r.db.Pool.QueryRow(ctx, `
		SELECT `+summarySelect+`
		FROM context_summaries s
		JOIN assistants a ON a.id = s.assistant_id AND a.deleted_at IS NULL
		WHERE s.user_id = $1 AND s.id = $2
	`, userID, summaryID)
	s, err := scanSummary(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return summary.Summary{}, domain.ErrNotFound
	}
	return s, err
}

// ClaimNextPending atomically claims the oldest eligible pending, retryable
// failed (after 30s backoff), or stale processing (>15m) epoch summary row.
func (r *SummaryRepository) ClaimNextPending(ctx context.Context, maxAttempts int) (summary.Summary, bool, error) {
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	row := r.db.Pool.QueryRow(ctx, `
		UPDATE context_summaries s
		SET status = 'processing', attempts = s.attempts + 1, started_at = now(), updated_at = now(), error_message = ''
		WHERE s.id = (
			SELECT s2.id
			FROM context_summaries s2
			JOIN assistants a ON a.id = s2.assistant_id AND a.deleted_at IS NULL
			WHERE s2.epoch < a.current_epoch
			  AND (s2.status = 'pending'
			       OR (s2.status = 'failed' AND s2.attempts < $1 AND s2.updated_at <= now() - interval '30 seconds')
			       OR (s2.status = 'processing' AND s2.attempts < $1 AND s2.started_at IS NOT NULL AND s2.started_at < now() - interval '15 minutes'))
			ORDER BY s2.created_at ASC
			LIMIT 1
			FOR UPDATE OF s2 SKIP LOCKED
		)
		RETURNING id, user_id, assistant_id, epoch, from_item_id, to_item_id, from_seq, to_seq,
		          time_from, time_to, status, attempts, summary_md, summary_text, lang, source_tokens,
		          summary_tokens, model, error_message, created_at, updated_at, started_at, finished_at, indexed_at
	`, maxAttempts)
	s, err := scanSummary(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return summary.Summary{}, false, nil
	}
	if err != nil {
		return summary.Summary{}, false, err
	}
	return s, true, nil
}

func (r *SummaryRepository) BeginAttempt(ctx context.Context, userID, assistantID uuid.UUID, epoch int) (summary.Summary, bool, error) {
	row := r.db.Pool.QueryRow(ctx, `
		UPDATE context_summaries s
		SET status = 'processing', attempts = s.attempts + 1, started_at = now(), updated_at = now(), error_message = ''
		WHERE s.id = (
			SELECT s2.id FROM context_summaries s2
			JOIN assistants a ON a.id = s2.assistant_id AND a.deleted_at IS NULL
			WHERE s2.user_id = $1 AND s2.assistant_id = $2 AND s2.epoch = $3
			  AND s2.epoch < a.current_epoch
			  AND (s2.status IN ('pending', 'failed')
			       OR (s2.status = 'processing' AND s2.started_at IS NOT NULL AND s2.started_at < now() - interval '15 minutes'))
			LIMIT 1
			FOR UPDATE OF s2
		)
		RETURNING id, user_id, assistant_id, epoch, from_item_id, to_item_id, from_seq, to_seq,
		          time_from, time_to, status, attempts, summary_md, summary_text, lang, source_tokens,
		          summary_tokens, model, error_message, created_at, updated_at, started_at, finished_at, indexed_at
	`, userID, assistantID, epoch)
	s, err := scanSummary(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return summary.Summary{}, false, nil
	}
	if err != nil {
		return summary.Summary{}, false, err
	}
	return s, true, nil
}

func (r *SummaryRepository) LoadItems(ctx context.Context, userID, assistantID uuid.UUID, epoch int) ([]summary.SourceItem, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT ci.id, ci.user_id, ci.assistant_id, ci.epoch, ci.step_no, ci.item_type, ci.model_name,
		       ci.payload, ci.search_text, ci.token_count, ci.created_at
		FROM context_items ci
		JOIN assistants a ON a.id = ci.assistant_id AND a.deleted_at IS NULL
		WHERE ci.user_id = $1 AND ci.assistant_id = $2 AND ci.epoch = $3
		ORDER BY ci.id ASC
	`, userID, assistantID, epoch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []summary.SourceItem
	for rows.Next() {
		var item summary.SourceItem
		var payload []byte
		if err := rows.Scan(&item.ID, &item.UserID, &item.AssistantID, &item.Epoch, &item.StepNo,
			&item.ItemType, &item.ModelName, &payload, &item.SearchText, &item.TokenCount, &item.CreatedAt); err != nil {
			return nil, err
		}
		item.Payload = json.RawMessage(payload)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *SummaryRepository) Complete(ctx context.Context, in summary.CompleteInput) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if err := lockActiveAssistant(ctx, tx, in.Summary.UserID, in.Summary.AssistantID); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return nil
			}
			return err
		}
		s := in.Summary
		tag, err := tx.Exec(ctx, `
			UPDATE context_summaries SET status = 'ready', summary_md = $4, summary_text = $5, lang = $6,
				source_tokens = $7, summary_tokens = $8, model = $9, error_message = '',
				updated_at = $10, finished_at = $10, indexed_at = $10
			WHERE id = $1 AND user_id = $2 AND assistant_id = $3 AND status = 'processing'
		`, s.ID, s.UserID, s.AssistantID, s.SummaryMD, s.SummaryText, s.Lang, s.SourceTokens,
			s.SummaryTokens, s.Model, s.UpdatedAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM context_summary_chunks WHERE summary_id = $1`, s.ID); err != nil {
			return err
		}
		for _, c := range in.Chunks {
			if _, err := tx.Exec(ctx, `
				INSERT INTO context_summary_chunks (id, summary_id, user_id, assistant_id, chunk_index, heading_path, content_md, content_text, token_count, created_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			`, c.ID, c.SummaryID, c.UserID, c.AssistantID, c.ChunkIndex, c.HeadingPath, c.ContentMD, c.ContentText, c.TokenCount, c.CreatedAt); err != nil {
				return err
			}
		}
		for itemID, text := range in.ItemTexts {
			if _, err := tx.Exec(ctx, `
				UPDATE context_items SET search_text = $4
				WHERE id = $3 AND user_id = $1 AND assistant_id = $2 AND item_type <> 'reasoning'
			`, s.UserID, s.AssistantID, itemID, text); err != nil {
				return err
			}
		}
		for _, ev := range in.Events {
			aggType := "context_item_chunk"
			if ev.EventType == search.EventSummaryChunkUpsert {
				aggType = "summary_chunk"
			}
			if err := insertOutboxTx(ctx, tx, aggType, ev); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *SummaryRepository) Cancel(ctx context.Context, userID, assistantID uuid.UUID, epoch int, reason string) error {
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE context_summaries SET status = 'cancelled', error_message = $4, updated_at = now()
		WHERE user_id = $1 AND assistant_id = $2 AND epoch = $3 AND status IN ('pending', 'processing', 'failed')
	`, userID, assistantID, epoch, reason)
	return err
}

func (r *SummaryRepository) Fail(ctx context.Context, userID, assistantID uuid.UUID, epoch int, cause string) error {
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE context_summaries SET status = 'failed', error_message = $4, updated_at = now()
		WHERE user_id = $1 AND assistant_id = $2 AND epoch = $3 AND status = 'processing'
	`, userID, assistantID, epoch, cause)
	return err
}

func (r *SummaryRepository) Coverage(ctx context.Context, userID, assistantID uuid.UUID) (summary.Coverage, error) {
	var cov summary.Coverage
	var pending []int32
	err := r.db.Pool.QueryRow(ctx, `
		SELECT a.current_epoch,
		       COALESCE(max(s.epoch) FILTER (WHERE s.status = 'ready'), 0),
		       COALESCE(max(s.epoch) FILTER (WHERE s.status = 'ready' AND s.indexed_at IS NOT NULL), 0),
		       COALESCE(array_agg(s.epoch ORDER BY s.epoch) FILTER (
		           WHERE s.status IN ('pending', 'processing', 'failed') AND s.epoch < a.current_epoch
		       ), '{}')
		FROM assistants a
		LEFT JOIN context_summaries s ON s.assistant_id = a.id AND s.user_id = a.user_id
		WHERE a.id = $1 AND a.user_id = $2 AND a.deleted_at IS NULL
		GROUP BY a.current_epoch
	`, assistantID, userID).Scan(&cov.CurrentEpoch, &cov.LastSummarizedEpoch, &cov.LastIndexedEpoch, &pending)
	if errors.Is(err, pgx.ErrNoRows) {
		return summary.Coverage{}, domain.ErrNotFound
	}
	if err != nil {
		return summary.Coverage{}, err
	}
	cov.PendingEpochs = make([]int, 0, len(pending))
	for _, e := range pending {
		cov.PendingEpochs = append(cov.PendingEpochs, int(e))
	}
	return cov, nil
}

func (r *SummaryRepository) GetSummaryChunksByIDs(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) ([]summary.Chunk, map[uuid.UUID]summary.Summary, error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT `+chunkSelect+`
		FROM context_summary_chunks c
		JOIN context_summaries s ON s.id = c.summary_id AND s.status = 'ready'
		JOIN assistants a ON a.id = c.assistant_id AND a.deleted_at IS NULL
		WHERE c.user_id = $1 AND c.id = ANY($2)
		ORDER BY c.summary_id, c.chunk_index
	`, userID, ids)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var chunks []summary.Chunk
	summaryIDs := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for rows.Next() {
		c, err := scanChunk(rows)
		if err != nil {
			return nil, nil, err
		}
		chunks = append(chunks, c)
		if _, ok := seen[c.SummaryID]; !ok {
			seen[c.SummaryID] = struct{}{}
			summaryIDs = append(summaryIDs, c.SummaryID)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	summaries, err := r.getSummariesByIDs(ctx, userID, summaryIDs)
	if err != nil {
		return nil, nil, err
	}
	return chunks, summaries, nil
}

func (r *SummaryRepository) getSummariesByIDs(ctx context.Context, userID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]summary.Summary, error) {
	out := make(map[uuid.UUID]summary.Summary, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT `+summarySelect+`
		FROM context_summaries s
		JOIN assistants a ON a.id = s.assistant_id AND a.deleted_at IS NULL
		WHERE s.user_id = $1 AND s.id = ANY($2) AND s.status = 'ready'
	`, userID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		s, err := scanSummary(rows)
		if err != nil {
			return nil, err
		}
		out[s.ID] = s
	}
	return out, rows.Err()
}

func (r *SummaryRepository) SearchSummariesFallback(ctx context.Context, in summary.SearchInput) ([]summary.SummaryHit, error) {
	pattern := "%" + in.Query + "%"
	limit := in.Limit
	if limit <= 0 {
		limit = 10
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT `+summarySelect+`, `+chunkSelect+`
		FROM context_summaries s
		JOIN context_summary_chunks c ON c.summary_id = s.id
		JOIN assistants a ON a.id = s.assistant_id AND a.deleted_at IS NULL
		WHERE s.user_id = $1 AND s.assistant_id = $2 AND s.status = 'ready'
		  AND (c.content_text ILIKE $3 OR s.summary_text ILIKE $3)
		  AND ($4::timestamptz IS NULL OR s.time_to >= $4)
		  AND ($5::timestamptz IS NULL OR s.time_from <= $5)
		ORDER BY s.epoch DESC, c.chunk_index ASC
		LIMIT $6
	`, in.UserID, in.AssistantID, pattern, in.TimeFrom, in.TimeTo, limit*5)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := make(map[uuid.UUID]*summary.SummaryHit)
	var order []uuid.UUID
	for rows.Next() {
		var s summary.Summary
		var c summary.Chunk
		if err := rows.Scan(
			&s.ID, &s.UserID, &s.AssistantID, &s.Epoch, &s.FromItemID, &s.ToItemID,
			&s.FromSeq, &s.ToSeq, &s.TimeFrom, &s.TimeTo, &s.Status, &s.Attempts, &s.SummaryMD, &s.SummaryText,
			&s.Lang, &s.SourceTokens, &s.SummaryTokens, &s.Model, &s.ErrorMessage, &s.CreatedAt, &s.UpdatedAt,
			&s.StartedAt, &s.FinishedAt, &s.IndexedAt,
			&c.ID, &c.SummaryID, &c.UserID, &c.AssistantID, &c.Epoch, &c.ChunkIndex,
			&c.HeadingPath, &c.ContentMD, &c.ContentText, &c.TokenCount, &c.TimeFrom, &c.TimeTo, &c.Lang, &c.CreatedAt,
		); err != nil {
			return nil, err
		}
		hit := byID[s.ID]
		if hit == nil {
			hit = &summary.SummaryHit{Summary: s, Score: 1.0 / float64(len(order)+1)}
			byID[s.ID] = hit
			order = append(order, s.ID)
		}
		hit.Chunks = append(hit.Chunks, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	hits := make([]summary.SummaryHit, 0, len(order))
	for _, id := range order {
		hits = append(hits, *byID[id])
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

func (r *SummaryRepository) GetItemsByIDs(ctx context.Context, userID, assistantID uuid.UUID, epoch int, ids []int64) ([]summary.SourceItem, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT ci.id, ci.user_id, ci.assistant_id, ci.epoch, ci.step_no, ci.item_type, ci.model_name,
		       ci.payload, ci.search_text, ci.token_count, ci.created_at
		FROM context_items ci
		JOIN assistants a ON a.id = ci.assistant_id AND a.deleted_at IS NULL
		WHERE ci.user_id = $1 AND ci.assistant_id = $2 AND ci.epoch = $3 AND ci.id = ANY($4)
		  AND ci.item_type <> 'reasoning'
		ORDER BY ci.id ASC
	`, userID, assistantID, epoch, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []summary.SourceItem
	for rows.Next() {
		var item summary.SourceItem
		var payload []byte
		if err := rows.Scan(&item.ID, &item.UserID, &item.AssistantID, &item.Epoch, &item.StepNo,
			&item.ItemType, &item.ModelName, &payload, &item.SearchText, &item.TokenCount, &item.CreatedAt); err != nil {
			return nil, err
		}
		item.Payload = json.RawMessage(payload)
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *SummaryRepository) SearchDetailsFallback(ctx context.Context, in summary.DetailInput) ([]summary.SourceItem, error) {
	pattern := "%" + in.Query + "%"
	limit := in.Limit
	if limit <= 0 {
		limit = 8
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT ci.id, ci.user_id, ci.assistant_id, ci.epoch, ci.step_no, ci.item_type, ci.model_name,
		       ci.payload, ci.search_text, ci.token_count, ci.created_at
		FROM context_items ci
		JOIN assistants a ON a.id = ci.assistant_id AND a.deleted_at IS NULL
		WHERE ci.user_id = $1 AND ci.assistant_id = $2 AND ci.epoch = $3
		  AND ci.item_type <> 'reasoning'
		  AND (ci.search_text ILIKE $4 OR ci.payload::text ILIKE $4)
		ORDER BY ci.created_at DESC
		LIMIT $5
	`, in.UserID, in.AssistantID, in.Epoch, pattern, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []summary.SourceItem
	for rows.Next() {
		var item summary.SourceItem
		var payload []byte
		if err := rows.Scan(&item.ID, &item.UserID, &item.AssistantID, &item.Epoch, &item.StepNo,
			&item.ItemType, &item.ModelName, &payload, &item.SearchText, &item.TokenCount, &item.CreatedAt); err != nil {
			return nil, err
		}
		item.Payload = json.RawMessage(payload)
		out = append(out, item)
	}
	return out, rows.Err()
}

// EnsureClosedEpochJobs backfills pending summary rows for already-closed epochs.
func (r *SummaryRepository) EnsureClosedEpochJobs(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, current_epoch FROM assistants
		WHERE deleted_at IS NULL AND current_epoch > 1
		ORDER BY updated_at ASC LIMIT $1
	`, limit)
	if err != nil {
		return 0, err
	}
	type asst struct {
		id     uuid.UUID
		userID uuid.UUID
		epoch  int
	}
	var list []asst
	for rows.Next() {
		var a asst
		if err := rows.Scan(&a.id, &a.userID, &a.epoch); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	count := 0
	for _, a := range list {
		for epoch := 1; epoch < a.epoch; epoch++ {
			err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
				return enqueueSummaryTx(ctx, tx, a.userID, a.id, epoch)
			})
			if err != nil {
				return count, err
			}
			count++
		}
	}
	return count, nil
}

// ScanSummariesForReindex emits ready summary chunks as outbox events.
func (r *SummaryRepository) ScanSummariesForReindex(ctx context.Context, userID *uuid.UUID, batchSize int, emit func([]search.OutboxEvent) error) error {
	if batchSize <= 0 {
		batchSize = 64
	}
	query := `
		SELECT ` + summarySelect + `, ` + chunkSelect + `
		FROM context_summary_chunks c
		JOIN context_summaries s ON s.id = c.summary_id AND s.status = 'ready'
		JOIN assistants a ON a.id = s.assistant_id AND a.deleted_at IS NULL`
	var rows pgx.Rows
	var err error
	if userID != nil {
		rows, err = r.db.Pool.Query(ctx, query+` WHERE s.user_id = $1 ORDER BY s.user_id, s.epoch, c.chunk_index`, *userID)
	} else {
		rows, err = r.db.Pool.Query(ctx, query+` ORDER BY s.user_id, s.epoch, c.chunk_index`)
	}
	if err != nil {
		return err
	}
	defer rows.Close()
	batch := make([]search.OutboxEvent, 0, batchSize)
	for rows.Next() {
		var s summary.Summary
		var c summary.Chunk
		if err := rows.Scan(
			&s.ID, &s.UserID, &s.AssistantID, &s.Epoch, &s.FromItemID, &s.ToItemID,
			&s.FromSeq, &s.ToSeq, &s.TimeFrom, &s.TimeTo, &s.Status, &s.Attempts, &s.SummaryMD, &s.SummaryText,
			&s.Lang, &s.SourceTokens, &s.SummaryTokens, &s.Model, &s.ErrorMessage, &s.CreatedAt, &s.UpdatedAt,
			&s.StartedAt, &s.FinishedAt, &s.IndexedAt,
			&c.ID, &c.SummaryID, &c.UserID, &c.AssistantID, &c.Epoch, &c.ChunkIndex,
			&c.HeadingPath, &c.ContentMD, &c.ContentText, &c.TokenCount, &c.TimeFrom, &c.TimeTo, &c.Lang, &c.CreatedAt,
		); err != nil {
			return err
		}
		summaryID := s.ID
		timeFrom, timeTo := s.TimeFrom, s.TimeTo
		batch = append(batch, search.OutboxEvent{
			EventID: uuid.New(), EventType: search.EventSummaryChunkUpsert, ID: c.ID,
			UserID: c.UserID, AssistantID: c.AssistantID, SummaryID: &summaryID, Epoch: c.Epoch,
			ChunkIndex: c.ChunkIndex, HeadingPath: c.HeadingPath, Content: c.ContentMD, Lang: c.Lang,
			TimeFrom: &timeFrom, TimeTo: &timeTo, IsActive: true, CreatedAt: c.CreatedAt, UpdatedAt: c.CreatedAt,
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

// ScanContextItemsForReindex emits detail chunks for closed epochs with ready summaries.
func (r *SummaryRepository) ScanContextItemsForReindex(ctx context.Context, userID *uuid.UUID, batchSize int, emit func([]search.OutboxEvent) error) error {
	if batchSize <= 0 {
		batchSize = 64
	}
	query := `
		SELECT ci.id, ci.user_id, ci.assistant_id, ci.epoch, ci.step_no, ci.item_type, ci.model_name,
		       ci.payload, ci.search_text, ci.token_count, ci.created_at, s.time_from, s.time_to, s.lang
		FROM context_items ci
		JOIN context_summaries s ON s.assistant_id = ci.assistant_id AND s.epoch = ci.epoch AND s.status = 'ready'
		JOIN assistants a ON a.id = ci.assistant_id AND a.deleted_at IS NULL
		WHERE ci.item_type <> 'reasoning'`
	var rows pgx.Rows
	var err error
	if userID != nil {
		rows, err = r.db.Pool.Query(ctx, query+` AND ci.user_id = $1 ORDER BY ci.user_id, ci.epoch, ci.id`, *userID)
	} else {
		rows, err = r.db.Pool.Query(ctx, query+` ORDER BY ci.user_id, ci.epoch, ci.id`)
	}
	if err != nil {
		return err
	}
	defer rows.Close()
	batch := make([]search.OutboxEvent, 0, batchSize)
	for rows.Next() {
		var item summary.SourceItem
		var payload []byte
		var timeFrom, timeTo time.Time
		var lang string
		if err := rows.Scan(&item.ID, &item.UserID, &item.AssistantID, &item.Epoch, &item.StepNo,
			&item.ItemType, &item.ModelName, &payload, &item.SearchText, &item.TokenCount, &item.CreatedAt,
			&timeFrom, &timeTo, &lang); err != nil {
			return err
		}
		item.Payload = json.RawMessage(payload)
		for _, c := range summary.BuildItemChunks(item) {
			tf, tt := timeFrom, timeTo
			batch = append(batch, search.OutboxEvent{
				EventID: uuid.New(), EventType: search.EventContextChunkUpsert,
				UserID: item.UserID, AssistantID: item.AssistantID, ItemID: c.ItemID, ItemType: c.ItemType,
				Epoch: item.Epoch, StepNo: c.StepNo, ChunkIndex: c.ChunkIndex, Content: c.Content,
				TokenCount: c.TokenCount, Lang: lang, TimeFrom: &tf, TimeTo: &tt, IsActive: true,
				CreatedAt: c.CreatedAt, UpdatedAt: c.CreatedAt,
			})
			if len(batch) >= batchSize {
				if err := emit(batch); err != nil {
					return err
				}
				batch = batch[:0]
			}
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
