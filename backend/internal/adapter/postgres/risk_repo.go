package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/risk"
)

const riskPolicyAdvisoryLockKey int64 = 78234102

// RiskRepository implements risk.Repository over PostgreSQL risk_policies, audit_events, and audit_outbox_events.
type RiskRepository struct {
	db *DB
}

// NewRiskRepository constructs a PostgreSQL risk policy repository.
func NewRiskRepository(db *DB) *RiskRepository {
	return &RiskRepository{db: db}
}

// GetActivePolicy returns the currently active risk policy snapshot.
func (r *RiskRepository) GetActivePolicy(ctx context.Context) (risk.Policy, error) {
	var (
		p       risk.Policy
		specRaw []byte
	)
	err := r.db.Pool.QueryRow(ctx, `
		SELECT version, active, spec, note, created_by, created_at
		FROM risk_policies
		WHERE active = TRUE
		LIMIT 1
	`).Scan(&p.Version, &p.Active, &specRaw, &p.Note, &p.CreatedBy, &p.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return risk.Policy{}, domain.ErrNotFound
	}
	if err != nil {
		return risk.Policy{}, fmt.Errorf("get active risk policy: %w", err)
	}
	if err := json.Unmarshal(specRaw, &p.Spec); err != nil {
		return risk.Policy{}, fmt.Errorf("unmarshal active risk policy spec: %w", err)
	}
	return p, nil
}

// ListPolicies returns recent risk policy versions ordered newest-first.
func (r *RiskRepository) ListPolicies(ctx context.Context, limit int) ([]risk.Policy, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT version, active, spec, note, created_by, created_at
		FROM risk_policies
		ORDER BY version DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("list risk_policies: %w", err)
	}
	defer rows.Close()

	out := make([]risk.Policy, 0)
	for rows.Next() {
		var (
			p       risk.Policy
			specRaw []byte
		)
		if err := rows.Scan(&p.Version, &p.Active, &specRaw, &p.Note, &p.CreatedBy, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan risk_policies: %w", err)
		}
		if err := json.Unmarshal(specRaw, &p.Spec); err != nil {
			return nil, fmt.Errorf("unmarshal risk policy spec v%d: %w", p.Version, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DispatchPolicy atomically allocates the next monotonic risk_policies version, marks it active,
// appends a hash-chained control-plane audit_events record, and emits BOTH Debezium outbox events:
//   - yuki.risk.policy.v1 (compacted Kafka topic for real-time api/worker/external Xray propagation)
//   - yuki.audit.events.v1 (high-volume ClickHouse/RustFS audit mirror)
func (r *RiskRepository) DispatchPolicy(
	ctx context.Context,
	spec risk.PolicySpec,
	note string,
	actorID uuid.UUID,
	auditEvent audit.Event,
	auditTopic string,
	riskTopic string,
) (risk.Policy, audit.Event, error) {
	specBytes, err := json.Marshal(spec)
	if err != nil {
		return risk.Policy{}, auditEvent, fmt.Errorf("marshal risk policy spec: %w", err)
	}

	var (
		savedPolicy risk.Policy
		savedAudit  audit.Event
	)
	err = r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, riskPolicyAdvisoryLockKey); err != nil {
			return fmt.Errorf("lock risk policy version allocation: %w", err)
		}

		var maxVer int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version), 0) FROM risk_policies`).Scan(&maxVer); err != nil {
			return fmt.Errorf("query max risk policy version: %w", err)
		}
		nextVer := maxVer + 1

		if _, err := tx.Exec(ctx, `UPDATE risk_policies SET active = FALSE WHERE active = TRUE`); err != nil {
			return fmt.Errorf("deactivate prior risk policy: %w", err)
		}

		savedPolicy = risk.Policy{
			Version:   nextVer,
			Active:    true,
			Spec:      spec,
			Note:      note,
			CreatedBy: &actorID,
		}
		if err := tx.QueryRow(ctx, `
			INSERT INTO risk_policies (version, active, spec, note, created_by)
			VALUES ($1, TRUE, $2::jsonb, $3, $4)
			RETURNING created_at
		`, nextVer, specBytes, note, actorID).Scan(&savedPolicy.CreatedAt); err != nil {
			return fmt.Errorf("insert risk policy v%d: %w", nextVer, err)
		}

		// 1. Emit compacted risk policy snapshot to yuki.risk.policy.v1 (routing_key="global").
		policyPayload, err := json.Marshal(savedPolicy)
		if err != nil {
			return fmt.Errorf("marshal policy outbox payload: %w", err)
		}
		if err := insertOutboxInTx(ctx, tx, riskTopic, "global", "risk.policy.updated", policyPayload); err != nil {
			return err
		}

		// 2. Append tamper-evident control-plane audit record + yuki.audit.events.v1 outbox event.
		auditEvent.ResourceID = fmt.Sprintf("v%d", nextVer)
		savedAudit, err = insertControlPlaneInTx(ctx, tx, auditEvent, auditTopic)
		if err != nil {
			return err
		}
		return nil
	})
	return savedPolicy, savedAudit, err
}
