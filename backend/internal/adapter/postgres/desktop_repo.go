package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AspirinMX/yuki/internal/core/desktop"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

// DesktopRepository implements desktop.Repository over PostgreSQL.
type DesktopRepository struct {
	db *DB
	q  desktopQueryer
}

type desktopQueryer interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func NewDesktopRepository(db *DB) *DesktopRepository {
	return &DesktopRepository{db: db, q: db.Pool}
}

func (r *DesktopRepository) WithAssistantLock(ctx context.Context, assistantID uuid.UUID, fn func(desktop.Store) error) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('desktop:' || $1::text, 0))`, assistantID.String()); err != nil {
			return err
		}
		return fn(&DesktopRepository{db: r.db, q: tx})
	})
}

func (r *DesktopRepository) GetByAssistant(ctx context.Context, userID, assistantID uuid.UUID) (desktop.Sandbox, error) {
	return scanDesktop(r.q.QueryRow(ctx, `
		SELECT id, user_id, assistant_id, external_id, envd_token_enc, traffic_token_enc,
		       vnc_password_enc, template_id, status, error_message,
		       last_started_at, paused_at, last_backup_at, created_at, updated_at
		FROM desktop_sandboxes WHERE user_id = $1 AND assistant_id = $2
	`, userID, assistantID))
}

func (r *DesktopRepository) GetByID(ctx context.Context, id uuid.UUID) (desktop.Sandbox, error) {
	return scanDesktop(r.q.QueryRow(ctx, `
		SELECT id, user_id, assistant_id, external_id, envd_token_enc, traffic_token_enc,
		       vnc_password_enc, template_id, status, error_message,
		       last_started_at, paused_at, last_backup_at, created_at, updated_at
		FROM desktop_sandboxes WHERE id = $1
	`, id))
}

func (r *DesktopRepository) Upsert(ctx context.Context, in desktop.Sandbox) (desktop.Sandbox, error) {
	return scanDesktop(r.q.QueryRow(ctx, `
		INSERT INTO desktop_sandboxes (
			id, user_id, assistant_id, external_id, envd_token_enc, traffic_token_enc,
			vnc_password_enc, template_id, status, error_message,
			last_started_at, paused_at, last_backup_at, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (user_id, assistant_id) DO UPDATE SET
			external_id = EXCLUDED.external_id,
			envd_token_enc = EXCLUDED.envd_token_enc,
			traffic_token_enc = EXCLUDED.traffic_token_enc,
			vnc_password_enc = EXCLUDED.vnc_password_enc,
			template_id = EXCLUDED.template_id,
			status = EXCLUDED.status,
			error_message = EXCLUDED.error_message,
			last_started_at = EXCLUDED.last_started_at,
			paused_at = EXCLUDED.paused_at,
			last_backup_at = EXCLUDED.last_backup_at,
			updated_at = EXCLUDED.updated_at
		RETURNING id, user_id, assistant_id, external_id, envd_token_enc, traffic_token_enc,
		          vnc_password_enc, template_id, status, error_message,
		          last_started_at, paused_at, last_backup_at, created_at, updated_at
	`, in.ID, in.UserID, in.AssistantID, in.ExternalID, in.EnvdTokenEnc, in.TrafficTokenEnc,
		in.VNCPasswordEnc, in.TemplateID, in.Status, in.ErrorMessage,
		in.LastStartedAt, in.PausedAt, in.LastBackupAt, in.CreatedAt, in.UpdatedAt))
}

func (r *DesktopRepository) RevokeViewerTickets(ctx context.Context, sandboxID uuid.UUID, now time.Time) error {
	_, err := r.q.Exec(ctx, `UPDATE desktop_viewer_tickets SET revoked_at = $2 WHERE sandbox_id = $1 AND revoked_at IS NULL`, sandboxID, now)
	return err
}

func (r *DesktopRepository) CreateViewerTicket(ctx context.Context, in desktop.ViewerTicket) error {
	_, err := r.q.Exec(ctx, `
		INSERT INTO desktop_viewer_tickets (id, sandbox_id, user_id, token_hash, expires_at, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)
	`, in.ID, in.SandboxID, in.UserID, in.TokenHash, in.ExpiresAt, in.CreatedAt)
	return err
}

func (r *DesktopRepository) ResolveViewerTicket(ctx context.Context, tokenHash string, now time.Time) (desktop.Sandbox, desktop.ViewerTicket, error) {
	var inst desktop.Sandbox
	var ticket desktop.ViewerTicket
	err := r.q.QueryRow(ctx, `
		SELECT s.id, s.user_id, s.assistant_id, s.external_id, s.envd_token_enc, s.traffic_token_enc,
		       s.vnc_password_enc, s.template_id, s.status, s.error_message,
		       s.last_started_at, s.paused_at, s.last_backup_at, s.created_at, s.updated_at,
		       t.id, t.sandbox_id, t.user_id, t.token_hash, t.expires_at, t.created_at
		FROM desktop_viewer_tickets t
		JOIN desktop_sandboxes s ON s.id = t.sandbox_id
		WHERE t.token_hash = $1 AND t.revoked_at IS NULL AND t.expires_at > $2
	`, tokenHash, now).Scan(
		&inst.ID, &inst.UserID, &inst.AssistantID, &inst.ExternalID, &inst.EnvdTokenEnc, &inst.TrafficTokenEnc,
		&inst.VNCPasswordEnc, &inst.TemplateID, &inst.Status, &inst.ErrorMessage,
		&inst.LastStartedAt, &inst.PausedAt, &inst.LastBackupAt, &inst.CreatedAt, &inst.UpdatedAt,
		&ticket.ID, &ticket.SandboxID, &ticket.UserID, &ticket.TokenHash, &ticket.ExpiresAt, &ticket.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return desktop.Sandbox{}, desktop.ViewerTicket{}, domain.ErrNotFound
	}
	return inst, ticket, err
}

func (r *DesktopRepository) AdminList(ctx context.Context, limit, offset int) ([]desktop.AdminSandbox, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	if err := r.q.QueryRow(ctx, `SELECT count(*) FROM desktop_sandboxes`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.q.Query(ctx, `
		SELECT COALESCE(NULLIF(u.display_name, ''), u.username), u.username, a.name,
		       d.template_id, d.status, d.error_message, d.last_started_at, d.paused_at, d.last_backup_at, d.created_at
		FROM desktop_sandboxes d
		JOIN users u ON u.id = d.user_id
		JOIN assistants a ON a.id = d.assistant_id
		ORDER BY d.updated_at DESC LIMIT $1 OFFSET $2
	`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]desktop.AdminSandbox, 0, limit)
	for rows.Next() {
		var row desktop.AdminSandbox
		if err := rows.Scan(&row.UserDisplay, &row.Username, &row.AssistantName, &row.TemplateID, &row.Status, &row.ErrorMessage, &row.LastStartedAt, &row.PausedAt, &row.LastBackupAt, &row.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, row)
	}
	return out, total, rows.Err()
}

func (r *DesktopRepository) GetDataKey(ctx context.Context, userID uuid.UUID) (desktop.DataKey, error) {
	var key desktop.DataKey
	err := r.q.QueryRow(ctx, `
		SELECT user_id, key_version, wrapped_dek, nonce, created_at, rotated_at
		FROM desktop_data_keys WHERE user_id = $1
	`, userID).Scan(&key.UserID, &key.KeyVersion, &key.WrappedDEK, &key.Nonce, &key.CreatedAt, &key.RotatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return desktop.DataKey{}, domain.ErrNotFound
	}
	return key, err
}

func (r *DesktopRepository) PutDataKey(ctx context.Context, in desktop.DataKey) error {
	_, err := r.q.Exec(ctx, `
		INSERT INTO desktop_data_keys (user_id, key_version, wrapped_dek, nonce, created_at, rotated_at)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (user_id) DO NOTHING
	`, in.UserID, in.KeyVersion, in.WrappedDEK, in.Nonce, in.CreatedAt, in.RotatedAt)
	return err
}

func (r *DesktopRepository) CreateBackup(ctx context.Context, in desktop.Backup) error {
	_, err := r.q.Exec(ctx, `
		INSERT INTO desktop_backups (id, user_id, sandbox_id, kind, restic_snapshot_id, key_version, size_bytes, created_at, verified_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
	`, in.ID, in.UserID, in.SandboxID, in.Kind, in.ResticSnapshotID, in.KeyVersion, in.SizeBytes, in.CreatedAt, in.VerifiedAt)
	return err
}

func (r *DesktopRepository) LatestBackup(ctx context.Context, sandboxID uuid.UUID) (desktop.Backup, error) {
	var b desktop.Backup
	err := r.q.QueryRow(ctx, `
		SELECT id, user_id, sandbox_id, kind, restic_snapshot_id, key_version, size_bytes, created_at, verified_at
		FROM desktop_backups WHERE sandbox_id = $1 ORDER BY created_at DESC LIMIT 1
	`, sandboxID).Scan(&b.ID, &b.UserID, &b.SandboxID, &b.Kind, &b.ResticSnapshotID, &b.KeyVersion, &b.SizeBytes, &b.CreatedAt, &b.VerifiedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return desktop.Backup{}, domain.ErrNotFound
	}
	return b, err
}

type desktopScanner interface {
	Scan(...any) error
}

func scanDesktop(row desktopScanner) (desktop.Sandbox, error) {
	var out desktop.Sandbox
	err := row.Scan(
		&out.ID, &out.UserID, &out.AssistantID, &out.ExternalID, &out.EnvdTokenEnc, &out.TrafficTokenEnc,
		&out.VNCPasswordEnc, &out.TemplateID, &out.Status, &out.ErrorMessage,
		&out.LastStartedAt, &out.PausedAt, &out.LastBackupAt, &out.CreatedAt, &out.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return desktop.Sandbox{}, domain.ErrNotFound
	}
	return out, err
}
