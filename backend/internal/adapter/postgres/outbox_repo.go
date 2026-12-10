package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/memory/search"
)

const (
	// DefaultOutboxMaxAttempts is the maximum number of delivery attempts before an outbox
	// row is marked dead-lettered (dead_lettered_at IS NOT NULL) for manual replay.
	DefaultOutboxMaxAttempts = 10
)

// MemoryOutboxRow represents a claimed row from memory_outbox_events.
type MemoryOutboxRow struct {
	ID        uuid.UUID
	EventType string
	Payload   []byte
	Attempts  int
}

// AuditOutboxRow represents a claimed row from audit_outbox_events.
type AuditOutboxRow struct {
	ID        uuid.UUID
	EventType string
	Payload   []byte
	Attempts  int
}

// OutboxRepository manages PostgreSQL-native leased work queues over
// memory_outbox_events and audit_outbox_events using FOR UPDATE SKIP LOCKED.
type OutboxRepository struct {
	db *DB
}

// NewOutboxRepository constructs an OutboxRepository backed by PostgreSQL.
func NewOutboxRepository(db *DB) *OutboxRepository {
	return &OutboxRepository{db: db}
}

// OutboxRetryBackoff computes bounded exponential backoff for a failed outbox attempt.
func OutboxRetryBackoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	shift := attempts - 1
	if shift > 9 {
		shift = 9
	}
	d := time.Duration(1<<shift) * 2 * time.Second
	const maxBackoff = 10 * time.Minute
	if d > maxBackoff {
		return maxBackoff
	}
	return d
}

// DecodeMemoryOutboxRow unmarshals a claimed memory_outbox_events row into a canonical OutboxEvent.
func DecodeMemoryOutboxRow(row MemoryOutboxRow) (search.OutboxEvent, error) {
	var ev search.OutboxEvent
	if err := json.Unmarshal(row.Payload, &ev); err != nil {
		return ev, fmt.Errorf("unmarshal memory outbox %s: %w", row.ID, err)
	}
	if ev.EventID == uuid.Nil {
		ev.EventID = row.ID
	}
	if strings.TrimSpace(ev.EventType) == "" {
		ev.EventType = row.EventType
	}
	if ev.EventType == "" {
		return ev, fmt.Errorf("memory outbox %s missing event_type", row.ID)
	}
	return ev, nil
}

// DecodeAuditOutboxRow unmarshals a claimed audit_outbox_events row into a canonical audit.Event.
func DecodeAuditOutboxRow(row AuditOutboxRow) (audit.Event, error) {
	var ev audit.Event
	if err := json.Unmarshal(row.Payload, &ev); err != nil {
		return ev, fmt.Errorf("unmarshal audit outbox %s: %w", row.ID, err)
	}
	if ev.ID == uuid.Nil {
		ev.ID = row.ID
	}
	if strings.TrimSpace(ev.Category) == "" {
		ev.Category = row.EventType
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	return ev, nil
}

// ClaimMemoryBatch atomically claims up to limit pending memory_outbox_events rows
// using FOR UPDATE SKIP LOCKED and extends their visibility lease.
func (r *OutboxRepository) ClaimMemoryBatch(ctx context.Context, limit int, lease time.Duration) ([]MemoryOutboxRow, error) {
	if limit <= 0 {
		limit = 64
	}
	if lease <= 0 {
		lease = 60 * time.Second
	}
	leaseSecs := int64(lease.Seconds())
	if leaseSecs < 5 {
		leaseSecs = 5
	}

	rows, err := r.db.Pool.Query(ctx, `
		WITH claimed AS (
			SELECT id
			FROM memory_outbox_events
			WHERE dead_lettered_at IS NULL AND next_attempt_at <= now()
			ORDER BY next_attempt_at ASC, created_at ASC
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE memory_outbox_events m
		SET next_attempt_at = now() + ($2::bigint * interval '1 second'),
		    attempts = m.attempts + 1
		FROM claimed c
		WHERE m.id = c.id
		RETURNING m.id, m.event_type, m.payload, m.attempts
	`, limit, leaseSecs)
	if err != nil {
		return nil, fmt.Errorf("claim memory_outbox_events: %w", err)
	}
	defer rows.Close()

	out := make([]MemoryOutboxRow, 0, limit)
	for rows.Next() {
		var row MemoryOutboxRow
		if err := rows.Scan(&row.ID, &row.EventType, &row.Payload, &row.Attempts); err != nil {
			return nil, fmt.Errorf("scan memory_outbox_events: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// AckMemoryBatch deletes successfully indexed memory_outbox_events rows.
func (r *OutboxRepository) AckMemoryBatch(ctx context.Context, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.db.Pool.Exec(ctx, `DELETE FROM memory_outbox_events WHERE id = ANY($1)`, ids)
	if err != nil {
		return fmt.Errorf("ack memory_outbox_events: %w", err)
	}
	return nil
}

// FailMemoryEvent schedules exponential retry or marks the row dead-lettered once attempts >= maxAttempts.
func (r *OutboxRepository) FailMemoryEvent(ctx context.Context, id uuid.UUID, attempts, maxAttempts int, errMsg string) error {
	if maxAttempts <= 0 {
		maxAttempts = DefaultOutboxMaxAttempts
	}
	errMsg = truncateOutboxError(errMsg)
	if attempts >= maxAttempts {
		_, err := r.db.Pool.Exec(ctx, `
			UPDATE memory_outbox_events
			SET dead_lettered_at = now(), last_error = $2
			WHERE id = $1
		`, id, errMsg)
		return err
	}
	backoffSecs := int64(OutboxRetryBackoff(attempts).Seconds())
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE memory_outbox_events
		SET next_attempt_at = now() + ($2::bigint * interval '1 second'),
		    last_error = $3
		WHERE id = $1
	`, id, backoffSecs, errMsg)
	return err
}

// ReplayDeadLetterMemory resets all dead-lettered memory_outbox_events rows for reprocessing.
func (r *OutboxRepository) ReplayDeadLetterMemory(ctx context.Context) (int64, error) {
	tag, err := r.db.Pool.Exec(ctx, `
		UPDATE memory_outbox_events
		SET dead_lettered_at = NULL,
		    attempts = 0,
		    last_error = '',
		    next_attempt_at = now()
		WHERE dead_lettered_at IS NOT NULL
	`)
	if err != nil {
		return 0, fmt.Errorf("replay dead-letter memory_outbox_events: %w", err)
	}
	return tag.RowsAffected(), nil
}

// ClaimAuditBatch atomically claims up to limit pending audit_outbox_events rows
// using FOR UPDATE SKIP LOCKED and extends their visibility lease.
func (r *OutboxRepository) ClaimAuditBatch(ctx context.Context, limit int, lease time.Duration) ([]AuditOutboxRow, error) {
	if limit <= 0 {
		limit = 200
	}
	if lease <= 0 {
		lease = 60 * time.Second
	}
	leaseSecs := int64(lease.Seconds())
	if leaseSecs < 5 {
		leaseSecs = 5
	}

	rows, err := r.db.Pool.Query(ctx, `
		WITH claimed AS (
			SELECT id
			FROM audit_outbox_events
			WHERE dead_lettered_at IS NULL
			  AND next_attempt_at <= now()
			  AND event_type <> 'risk.policy.updated'
			ORDER BY next_attempt_at ASC, created_at ASC
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		UPDATE audit_outbox_events a
		SET next_attempt_at = now() + ($2::bigint * interval '1 second'),
		    attempts = a.attempts + 1
		FROM claimed c
		WHERE a.id = c.id
		RETURNING a.id, a.event_type, a.payload, a.attempts
	`, limit, leaseSecs)
	if err != nil {
		return nil, fmt.Errorf("claim audit_outbox_events: %w", err)
	}
	defer rows.Close()

	out := make([]AuditOutboxRow, 0, limit)
	for rows.Next() {
		var row AuditOutboxRow
		if err := rows.Scan(&row.ID, &row.EventType, &row.Payload, &row.Attempts); err != nil {
			return nil, fmt.Errorf("scan audit_outbox_events: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// AckAuditBatch deletes successfully archived audit_outbox_events rows.
func (r *OutboxRepository) AckAuditBatch(ctx context.Context, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := r.db.Pool.Exec(ctx, `DELETE FROM audit_outbox_events WHERE id = ANY($1)`, ids)
	if err != nil {
		return fmt.Errorf("ack audit_outbox_events: %w", err)
	}
	return nil
}

// FailAuditEvent schedules exponential retry or marks the audit row dead-lettered.
func (r *OutboxRepository) FailAuditEvent(ctx context.Context, id uuid.UUID, attempts, maxAttempts int, errMsg string) error {
	if maxAttempts <= 0 {
		maxAttempts = DefaultOutboxMaxAttempts
	}
	errMsg = truncateOutboxError(errMsg)
	if attempts >= maxAttempts {
		_, err := r.db.Pool.Exec(ctx, `
			UPDATE audit_outbox_events
			SET dead_lettered_at = now(), last_error = $2
			WHERE id = $1
		`, id, errMsg)
		return err
	}
	backoffSecs := int64(OutboxRetryBackoff(attempts).Seconds())
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE audit_outbox_events
		SET next_attempt_at = now() + ($2::bigint * interval '1 second'),
		    last_error = $3
		WHERE id = $1
	`, id, backoffSecs, errMsg)
	return err
}

// ReplayDeadLetterAudit resets all dead-lettered audit_outbox_events rows for reprocessing.
func (r *OutboxRepository) ReplayDeadLetterAudit(ctx context.Context) (int64, error) {
	tag, err := r.db.Pool.Exec(ctx, `
		UPDATE audit_outbox_events
		SET dead_lettered_at = NULL,
		    attempts = 0,
		    last_error = '',
		    next_attempt_at = now()
		WHERE dead_lettered_at IS NOT NULL
	`)
	if err != nil {
		return 0, fmt.Errorf("replay dead-letter audit_outbox_events: %w", err)
	}
	return tag.RowsAffected(), nil
}

func truncateOutboxError(msg string) string {
	msg = strings.TrimSpace(msg)
	if len(msg) > 1000 {
		return msg[:1000]
	}
	return msg
}
