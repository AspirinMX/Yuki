package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
)

// SandboxRepository implements sandbox.Repository backed by PostgreSQL assistant_sandboxes.
type SandboxRepository struct {
	db *DB
}

func NewSandboxRepository(db *DB) *SandboxRepository {
	return &SandboxRepository{db: db}
}

func (r *SandboxRepository) GetByAssistant(ctx context.Context, userID, assistantID uuid.UUID) (sandbox.Instance, error) {
	var inst sandbox.Instance
	err := r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, assistant_id, provider, external_sandbox_id, snapshot_id, template_id,
		       status, auth_token_enc, idle_timeout_sec, last_active_at, created_at, updated_at
		FROM assistant_sandboxes
		WHERE user_id = $1 AND assistant_id = $2
	`, userID, assistantID).Scan(
		&inst.ID, &inst.UserID, &inst.AssistantID, &inst.Provider, &inst.ExternalSandboxID,
		&inst.SnapshotID, &inst.TemplateID, &inst.Status, &inst.AuthTokenEnc,
		&inst.IdleTimeoutSec, &inst.LastActiveAt, &inst.CreatedAt, &inst.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return sandbox.Instance{}, domain.ErrNotFound
	}
	return inst, err
}

func (r *SandboxRepository) Upsert(ctx context.Context, inst sandbox.Instance) (sandbox.Instance, error) {
	var out sandbox.Instance
	err := r.db.Pool.QueryRow(ctx, `
		INSERT INTO assistant_sandboxes (
			id, user_id, assistant_id, provider, external_sandbox_id, snapshot_id, template_id,
			status, auth_token_enc, idle_timeout_sec, last_active_at, created_at, updated_at
		)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		ON CONFLICT (user_id, assistant_id) DO UPDATE SET
			provider = EXCLUDED.provider,
			external_sandbox_id = EXCLUDED.external_sandbox_id,
			snapshot_id = EXCLUDED.snapshot_id,
			template_id = EXCLUDED.template_id,
			status = EXCLUDED.status,
			auth_token_enc = EXCLUDED.auth_token_enc,
			idle_timeout_sec = EXCLUDED.idle_timeout_sec,
			last_active_at = EXCLUDED.last_active_at,
			updated_at = EXCLUDED.updated_at
		RETURNING id, user_id, assistant_id, provider, external_sandbox_id, snapshot_id, template_id,
		          status, auth_token_enc, idle_timeout_sec, last_active_at, created_at, updated_at
	`, inst.ID, inst.UserID, inst.AssistantID, inst.Provider, inst.ExternalSandboxID,
		inst.SnapshotID, inst.TemplateID, inst.Status, inst.AuthTokenEnc,
		inst.IdleTimeoutSec, inst.LastActiveAt, inst.CreatedAt, inst.UpdatedAt).Scan(
		&out.ID, &out.UserID, &out.AssistantID, &out.Provider, &out.ExternalSandboxID,
		&out.SnapshotID, &out.TemplateID, &out.Status, &out.AuthTokenEnc,
		&out.IdleTimeoutSec, &out.LastActiveAt, &out.CreatedAt, &out.UpdatedAt,
	)
	return out, err
}

func (r *SandboxRepository) TouchActivity(ctx context.Context, id uuid.UUID, activeAt time.Time) error {
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE assistant_sandboxes SET last_active_at = $2, updated_at = $2 WHERE id = $1
	`, id, activeAt)
	return err
}

func (r *SandboxRepository) ListIdleRunning(ctx context.Context, now time.Time, limit int) ([]sandbox.Instance, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, assistant_id, provider, external_sandbox_id, snapshot_id, template_id,
		       status, auth_token_enc, idle_timeout_sec, last_active_at, created_at, updated_at
		FROM assistant_sandboxes
		WHERE status = 'running'
		  AND last_active_at IS NOT NULL
		  AND last_active_at + make_interval(secs => idle_timeout_sec) <= $1
		ORDER BY last_active_at ASC
		LIMIT $2
	`, now, limit)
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
			&inst.IdleTimeoutSec, &inst.LastActiveAt, &inst.CreatedAt, &inst.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, inst)
	}
	return out, rows.Err()
}
