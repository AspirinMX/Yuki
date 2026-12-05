package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/pkg/id"
)

const auditChainAdvisoryLockKey int64 = 78234101

// AuditRepository implements audit.Repository over PostgreSQL audit_events and audit_outbox_events.
type AuditRepository struct {
	db *DB
}

// NewAuditRepository constructs a PostgreSQL audit repository.
func NewAuditRepository(db *DB) *AuditRepository {
	return &AuditRepository{db: db}
}

// InsertControlPlaneWithOutbox appends a hash-chained control-plane audit event into audit_events
// and atomically emits a Debezium outbox record into audit_outbox_events for Kafka -> ClickHouse/RustFS.
func (r *AuditRepository) InsertControlPlaneWithOutbox(ctx context.Context, ev audit.Event, auditTopic string) (audit.Event, error) {
	var saved audit.Event
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		var txErr error
		saved, txErr = insertControlPlaneInTx(ctx, tx, ev, auditTopic)
		return txErr
	})
	return saved, err
}

func insertControlPlaneInTx(ctx context.Context, tx pgx.Tx, ev audit.Event, auditTopic string) (audit.Event, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, auditChainAdvisoryLockKey); err != nil {
		return ev, fmt.Errorf("lock audit hash chain: %w", err)
	}

	prevHash := "GENESIS"
	err := tx.QueryRow(ctx, `SELECT event_hash FROM audit_events ORDER BY seq DESC LIMIT 1`).Scan(&prevHash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ev, fmt.Errorf("read latest audit hash: %w", err)
	}
	if prevHash == "" {
		prevHash = "GENESIS"
	}

	ev.PrevHash = prevHash
	ev.EventHash = audit.ComputeEventHash(prevHash, ev)
	metaJSON := []byte(`{}`)
	if len(ev.Metadata) > 0 {
		metaJSON = ev.Metadata
	}

	err = tx.QueryRow(ctx, `
		INSERT INTO audit_events (
			id, category, action, severity, outcome, actor_type, actor_id,
			target_user_id, assistant_id, resource_type, resource_id,
			request_id, trace_id, ip, user_agent, metadata, prev_hash, event_hash, created_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7,
			$8, $9, $10, $11,
			$12, $13, $14, $15, $16::jsonb, $17, $18, $19
		)
		RETURNING seq, created_at
	`,
		ev.ID, ev.Category, ev.Action, ev.Severity, ev.Outcome, ev.ActorType, ev.ActorID,
		ev.TargetUserID, ev.AssistantID, ev.ResourceType, ev.ResourceID,
		ev.RequestID, ev.TraceID, ev.IP, ev.UserAgent, metaJSON, ev.PrevHash, ev.EventHash, ev.Timestamp,
	).Scan(&ev.Seq, &ev.Timestamp)
	if err != nil {
		return ev, fmt.Errorf("insert audit_events: %w", err)
	}

	if strings.TrimSpace(auditTopic) != "" {
		payload, err := json.Marshal(ev)
		if err != nil {
			return ev, fmt.Errorf("marshal audit outbox event: %w", err)
		}
		routingKey := ev.TargetUserID
		if routingKey == "" {
			routingKey = ev.ActorID
		}
		if routingKey == "" {
			routingKey = ev.ID.String()
		}
		if err := insertOutboxInTx(ctx, tx, auditTopic, routingKey, ev.Category, payload); err != nil {
			return ev, err
		}
	}
	return ev, nil
}

// InsertOutboxEvent writes a single high-volume audit telemetry record directly to audit_outbox_events
// so Debezium streams it into Kafka -> ClickHouse + RustFS without bloating PG audit_events.
func (r *AuditRepository) InsertOutboxEvent(ctx context.Context, eventID uuid.UUID, topic, routingKey, eventType string, payload []byte) error {
	_, err := r.db.Pool.Exec(ctx, `
		INSERT INTO audit_outbox_events (id, topic_name, routing_key, event_type, payload)
		VALUES ($1, $2, $3, $4, $5::jsonb)
		ON CONFLICT (id) DO NOTHING
	`, eventID, topic, routingKey, eventType, payload)
	if err != nil {
		return fmt.Errorf("insert audit_outbox_events: %w", err)
	}
	return nil
}

func insertOutboxInTx(ctx context.Context, tx pgx.Tx, topic, routingKey, eventType string, payload []byte) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO audit_outbox_events (id, topic_name, routing_key, event_type, payload)
		VALUES ($1, $2, $3, $4, $5::jsonb)
	`, id.New(), topic, routingKey, eventType, payload)
	if err != nil {
		return fmt.Errorf("insert audit_outbox_events in tx: %w", err)
	}
	return nil
}

// ListControlPlane queries ONLY low-frequency PG audit_events rows for the Admin Console.
func (r *AuditRepository) ListControlPlane(ctx context.Context, filter audit.ListFilter) ([]audit.Event, error) {
	where := make([]string, 0, 6)
	args := make([]any, 0, 8)
	argIdx := 1

	if s := strings.TrimSpace(filter.ActorID); s != "" {
		where = append(where, fmt.Sprintf("actor_id = $%d", argIdx))
		args = append(args, s)
		argIdx++
	}
	if s := strings.TrimSpace(filter.Action); s != "" {
		where = append(where, fmt.Sprintf("action = $%d", argIdx))
		args = append(args, s)
		argIdx++
	}
	if s := strings.TrimSpace(filter.Severity); s != "" {
		where = append(where, fmt.Sprintf("severity = $%d", argIdx))
		args = append(args, s)
		argIdx++
	}
	if s := strings.TrimSpace(filter.Outcome); s != "" {
		where = append(where, fmt.Sprintf("outcome = $%d", argIdx))
		args = append(args, s)
		argIdx++
	}
	if filter.From != nil {
		where = append(where, fmt.Sprintf("created_at >= $%d", argIdx))
		args = append(args, filter.From.UTC())
		argIdx++
	}
	if filter.To != nil {
		where = append(where, fmt.Sprintf("created_at <= $%d", argIdx))
		args = append(args, filter.To.UTC())
		argIdx++
	}

	query := `
		SELECT seq, id, category, action, severity, outcome, actor_type, actor_id,
		       target_user_id, assistant_id, resource_type, resource_id,
		       request_id, trace_id, ip, user_agent, metadata, prev_hash, event_hash, created_at
		FROM audit_events
	`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += fmt.Sprintf(" ORDER BY seq DESC LIMIT $%d OFFSET $%d", argIdx, argIdx+1)
	args = append(args, filter.Limit, filter.Offset)

	rows, err := r.db.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list audit_events: %w", err)
	}
	defer rows.Close()

	out := make([]audit.Event, 0)
	for rows.Next() {
		var ev audit.Event
		var meta []byte
		if err := rows.Scan(
			&ev.Seq, &ev.ID, &ev.Category, &ev.Action, &ev.Severity, &ev.Outcome, &ev.ActorType, &ev.ActorID,
			&ev.TargetUserID, &ev.AssistantID, &ev.ResourceType, &ev.ResourceID,
			&ev.RequestID, &ev.TraceID, &ev.IP, &ev.UserAgent, &meta, &ev.PrevHash, &ev.EventHash, &ev.Timestamp,
		); err != nil {
			return nil, fmt.Errorf("scan audit_events: %w", err)
		}
		ev.Metadata = json.RawMessage(meta)
		out = append(out, ev)
	}
	return out, rows.Err()
}
