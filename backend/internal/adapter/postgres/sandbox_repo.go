package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
)

// SandboxRepository implements sandbox.Repository backed by PostgreSQL assistant_sandboxes.
type SandboxRepository struct {
	db *DB
	q  sandboxQueryer
}

type sandboxQueryer interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func NewSandboxRepository(db *DB) *SandboxRepository {
	return &SandboxRepository{db: db, q: db.Pool}
}

func (r *SandboxRepository) WithAssistantLock(ctx context.Context, assistantID uuid.UUID, fn func(sandbox.LifecycleStore) error) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sandbox:' || $1::text, 0))`, assistantID.String()); err != nil {
			return err
		}
		return fn(&SandboxRepository{db: r.db, q: tx})
	})
}

func (r *SandboxRepository) RequireActiveAssistant(ctx context.Context, userID, assistantID uuid.UUID) error {
	var id uuid.UUID
	err := r.q.QueryRow(ctx, `SELECT id FROM assistants WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL FOR KEY SHARE`, assistantID, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	return err
}

func (r *SandboxRepository) Retire(ctx context.Context, inst sandbox.Instance, now time.Time) error {
	_, err := r.q.Exec(ctx, `
  UPDATE assistant_sandboxes SET retired_at = $4, updated_at = $4, status = $5, snapshot_id = $6, provider_timeout_sec = $7
  WHERE id = $1 AND user_id = $2 AND assistant_id = $3 AND retired_at IS NULL
 `, inst.ID, inst.UserID, inst.AssistantID, now, inst.Status, inst.SnapshotID, inst.ProviderTimeoutSec)
	return err
}

func (r *SandboxRepository) GetByAssistant(ctx context.Context, userID, assistantID uuid.UUID) (sandbox.Instance, error) {
	var inst sandbox.Instance
	err := r.q.QueryRow(ctx, `
		SELECT id, user_id, assistant_id, provider, external_sandbox_id, snapshot_id, template_id,
		       status, auth_token_enc, idle_timeout_sec, provider_timeout_sec, last_active_at, created_at, updated_at
		FROM assistant_sandboxes
		WHERE user_id = $1 AND assistant_id = $2 AND retired_at IS NULL
	`, userID, assistantID).Scan(
		&inst.ID, &inst.UserID, &inst.AssistantID, &inst.Provider, &inst.ExternalSandboxID,
		&inst.SnapshotID, &inst.TemplateID, &inst.Status, &inst.AuthTokenEnc,
		&inst.IdleTimeoutSec, &inst.ProviderTimeoutSec, &inst.LastActiveAt, &inst.CreatedAt, &inst.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return sandbox.Instance{}, domain.ErrNotFound
	}
	return inst, err
}

func (r *SandboxRepository) Upsert(ctx context.Context, inst sandbox.Instance) (sandbox.Instance, error) {
	var out sandbox.Instance
	err := r.q.QueryRow(ctx, `
		INSERT INTO assistant_sandboxes (
			id, user_id, assistant_id, provider, external_sandbox_id, snapshot_id, template_id,
			status, auth_token_enc, idle_timeout_sec, provider_timeout_sec, last_active_at, created_at, updated_at
		)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (user_id, assistant_id) WHERE retired_at IS NULL DO UPDATE SET
			provider = EXCLUDED.provider,
			external_sandbox_id = EXCLUDED.external_sandbox_id,
			snapshot_id = EXCLUDED.snapshot_id,
			template_id = EXCLUDED.template_id,
			status = EXCLUDED.status,
			auth_token_enc = EXCLUDED.auth_token_enc,
			avc_checked_at = CASE
				WHEN assistant_sandboxes.external_sandbox_id = EXCLUDED.external_sandbox_id THEN assistant_sandboxes.avc_checked_at
			END,
			maintenance_checked_at = CASE
				WHEN assistant_sandboxes.external_sandbox_id = EXCLUDED.external_sandbox_id THEN assistant_sandboxes.maintenance_checked_at
			END,
			idle_timeout_sec = EXCLUDED.idle_timeout_sec,
			provider_timeout_sec = EXCLUDED.provider_timeout_sec,
			last_active_at = EXCLUDED.last_active_at,
			updated_at = EXCLUDED.updated_at
		RETURNING id, user_id, assistant_id, provider, external_sandbox_id, snapshot_id, template_id,
		          status, auth_token_enc, idle_timeout_sec, provider_timeout_sec, last_active_at, created_at, updated_at
	`, inst.ID, inst.UserID, inst.AssistantID, inst.Provider, inst.ExternalSandboxID,
		inst.SnapshotID, inst.TemplateID, inst.Status, inst.AuthTokenEnc,
		inst.IdleTimeoutSec, inst.ProviderTimeoutSec, inst.LastActiveAt, inst.CreatedAt, inst.UpdatedAt).Scan(
		&out.ID, &out.UserID, &out.AssistantID, &out.Provider, &out.ExternalSandboxID,
		&out.SnapshotID, &out.TemplateID, &out.Status, &out.AuthTokenEnc,
		&out.IdleTimeoutSec, &out.ProviderTimeoutSec, &out.LastActiveAt, &out.CreatedAt, &out.UpdatedAt,
	)
	return out, err
}

func (r *SandboxRepository) AddGuestUse(ctx context.Context, instanceID uuid.UUID, externalID string, leaseID uuid.UUID, expiresAt time.Time) error {
	_, err := r.q.Exec(ctx, `
		INSERT INTO sandbox_guest_uses (id, sandbox_id, external_sandbox_id, expires_at)
		VALUES ($1, $2, $3, $4)
	`, leaseID, instanceID, externalID, expiresAt)
	return err
}

func (r *SandboxRepository) HasGuestUse(ctx context.Context, instanceID uuid.UUID, externalID string, now time.Time) (bool, error) {
	var active bool
	err := r.q.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM sandbox_guest_uses
			WHERE sandbox_id = $1 AND external_sandbox_id = $2 AND expires_at > $3)
	`, instanceID, externalID, now).Scan(&active)
	return active, err
}

func (r *SandboxRepository) ReleaseGuestUse(ctx context.Context, leaseID uuid.UUID, externalID string, now time.Time) error {
	_, err := r.q.Exec(ctx, `
		WITH released AS (
			DELETE FROM sandbox_guest_uses WHERE id = $1 RETURNING sandbox_id
		)
		UPDATE assistant_sandboxes SET last_active_at = GREATEST(last_active_at, $3), updated_at = GREATEST(updated_at, $3)
		FROM released WHERE assistant_sandboxes.id = released.sandbox_id
			AND external_sandbox_id = $2 AND status = 'running' AND retired_at IS NULL
	`, leaseID, externalID, now)
	return err
}

func (r *SandboxRepository) ListMaintenanceCandidates(ctx context.Context, now time.Time, limit int) ([]sandbox.Instance, error) {
	if _, err := r.db.Pool.Exec(ctx, `DELETE FROM sandbox_guest_uses WHERE expires_at <= $1`, now); err != nil {
		return nil, err
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, provider, external_sandbox_id, snapshot_id, template_id,
		       status, auth_token_enc, idle_timeout_sec, provider_timeout_sec, last_active_at, created_at, updated_at
		FROM assistant_sandboxes
		WHERE retired_at IS NULL AND status IN ('running', 'paused') AND external_sandbox_id <> ''
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = assistant_sandboxes.assistant_id AND a.deleted_at IS NULL)
		  AND (provider_timeout_sec = 0 OR (status = 'running'
		    AND last_active_at + make_interval(secs => idle_timeout_sec) <= $1
		    AND NOT EXISTS (SELECT 1 FROM sandbox_guest_uses u
			WHERE u.sandbox_id = assistant_sandboxes.id
				AND u.external_sandbox_id = assistant_sandboxes.external_sandbox_id AND u.expires_at > $1)))
		ORDER BY maintenance_checked_at NULLS FIRST, last_active_at, id
		LIMIT $2
	`, now, limit)
	return scanSandboxes(rows, err)
}

func (r *SandboxRepository) MarkMaintenanceChecked(ctx context.Context, instanceID uuid.UUID, externalID string, now time.Time) error {
	_, err := r.q.Exec(ctx, `
		UPDATE assistant_sandboxes SET maintenance_checked_at = $3 WHERE id = $1 AND external_sandbox_id = $2
	`, instanceID, externalID, now)
	return err
}

func (r *SandboxRepository) ListRunningForAVC(ctx context.Context, limit int) ([]sandbox.Instance, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, provider, external_sandbox_id, snapshot_id, template_id,
		       status, auth_token_enc, idle_timeout_sec, provider_timeout_sec, last_active_at, created_at, updated_at
		FROM assistant_sandboxes
		WHERE retired_at IS NULL AND status = 'running' AND external_sandbox_id <> ''
   AND EXISTS (SELECT 1 FROM assistants a WHERE a.id = assistant_sandboxes.assistant_id AND a.deleted_at IS NULL)
		ORDER BY avc_checked_at NULLS FIRST, id
		LIMIT $1
	`, limit)
	return scanSandboxes(rows, err)
}

func (r *SandboxRepository) MarkAVCChecked(ctx context.Context, instanceID uuid.UUID, externalID string, now time.Time) error {
	_, err := r.q.Exec(ctx, `
		UPDATE assistant_sandboxes SET avc_checked_at = $3 WHERE id = $1 AND external_sandbox_id = $2
	`, instanceID, externalID, now)
	return err
}

func scanSandboxes(rows pgx.Rows, err error) ([]sandbox.Instance, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]sandbox.Instance, 0)
	for rows.Next() {
		var inst sandbox.Instance
		if err := rows.Scan(
			&inst.ID, &inst.UserID, &inst.AssistantID, &inst.Provider, &inst.ExternalSandboxID,
			&inst.SnapshotID, &inst.TemplateID, &inst.Status, &inst.AuthTokenEnc,
			&inst.IdleTimeoutSec, &inst.ProviderTimeoutSec, &inst.LastActiveAt, &inst.CreatedAt, &inst.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, inst)
	}
	return out, rows.Err()
}
