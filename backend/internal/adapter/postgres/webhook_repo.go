package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/webhook"
)

// WebhookRepository implements webhook.Repository over PostgreSQL.
type WebhookRepository struct {
	db *DB
}

func NewWebhookRepository(db *DB) *WebhookRepository {
	return &WebhookRepository{db: db}
}

func scanWebhook(row pgx.Row) (webhook.Webhook, error) {
	var wh webhook.Webhook
	err := row.Scan(
		&wh.ID,
		&wh.UserID,
		&wh.AssistantID,
		&wh.Name,
		&wh.Description,
		&wh.TokenHash,
		&wh.TokenCiphertext,
		&wh.TokenPrefix,
		&wh.Enabled,
		&wh.DisabledByAdmin,
		&wh.TriggerCount,
		&wh.LastTriggeredAt,
		&wh.LastStatus,
		&wh.LastError,
		&wh.CreatedAt,
		&wh.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return webhook.Webhook{}, domain.ErrNotFound
	}
	return wh, err
}

func scanAdminWebhook(row pgx.Row) (webhook.AdminWebhook, error) {
	var wh webhook.AdminWebhook
	err := row.Scan(
		&wh.ID,
		&wh.UserID,
		&wh.UserEmail,
		&wh.Username,
		&wh.UserDisplayName,
		&wh.AssistantID,
		&wh.AssistantName,
		&wh.Name,
		&wh.Description,
		&wh.TokenPrefix,
		&wh.Enabled,
		&wh.DisabledByAdmin,
		&wh.TriggerCount,
		&wh.LastTriggeredAt,
		&wh.LastStatus,
		&wh.LastError,
		&wh.CreatedAt,
		&wh.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return webhook.AdminWebhook{}, domain.ErrNotFound
	}
	return wh, err
}

const webhookSelectCols = `
	id, user_id, assistant_id, name, description,
	token_hash, token_ciphertext, token_prefix,
	enabled, disabled_by_admin, trigger_count,
	last_triggered_at, last_status, last_error,
	created_at, updated_at
`

func (r *WebhookRepository) ListByAssistant(ctx context.Context, userID, assistantID uuid.UUID) ([]webhook.Webhook, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT `+webhookSelectCols+`
		FROM assistant_webhooks
		WHERE user_id = $1 AND assistant_id = $2 AND deleted_at IS NULL
		ORDER BY created_at DESC
	`, userID, assistantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []webhook.Webhook
	for rows.Next() {
		wh, err := scanWebhook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, wh)
	}
	return out, rows.Err()
}

func (r *WebhookRepository) CountByAssistant(ctx context.Context, userID, assistantID uuid.UUID) (int, error) {
	var count int
	err := r.db.Pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM assistant_webhooks
		WHERE user_id = $1 AND assistant_id = $2 AND deleted_at IS NULL
	`, userID, assistantID).Scan(&count)
	return count, err
}

func (r *WebhookRepository) GetByID(ctx context.Context, userID, webhookID uuid.UUID) (webhook.Webhook, error) {
	return scanWebhook(r.db.Pool.QueryRow(ctx, `
		SELECT `+webhookSelectCols+`
		FROM assistant_webhooks
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, webhookID, userID))
}

func (r *WebhookRepository) GetAdminByID(ctx context.Context, webhookID uuid.UUID) (webhook.AdminWebhook, error) {
	return scanAdminWebhook(r.db.Pool.QueryRow(ctx, `
		SELECT w.id, w.user_id, u.email, u.username, u.display_name,
		       w.assistant_id, a.name, w.name, w.description, w.token_prefix,
		       w.enabled, w.disabled_by_admin, w.trigger_count,
		       w.last_triggered_at, w.last_status, w.last_error,
		       w.created_at, w.updated_at
		FROM assistant_webhooks w
		JOIN users u ON u.id = w.user_id
		JOIN assistants a ON a.id = w.assistant_id
		WHERE w.id = $1 AND w.deleted_at IS NULL
	`, webhookID))
}

// GetActiveByTokenHash resolves an inbound token only if the webhook, assistant, and owner account are all active.
func (r *WebhookRepository) GetActiveByTokenHash(ctx context.Context, tokenHash string) (webhook.Webhook, error) {
	return scanWebhook(r.db.Pool.QueryRow(ctx, `
		SELECT w.id, w.user_id, w.assistant_id, w.name, w.description,
		       w.token_hash, w.token_ciphertext, w.token_prefix,
		       w.enabled, w.disabled_by_admin, w.trigger_count,
		       w.last_triggered_at, w.last_status, w.last_error,
		       w.created_at, w.updated_at
		FROM assistant_webhooks w
		JOIN assistants a ON a.id = w.assistant_id AND a.deleted_at IS NULL
		JOIN users u ON u.id = w.user_id AND u.status = 'active'
		WHERE w.token_hash = $1 AND w.deleted_at IS NULL
	`, tokenHash))
}

func (r *WebhookRepository) Create(ctx context.Context, wh webhook.Webhook) (webhook.Webhook, error) {
	return scanWebhook(r.db.Pool.QueryRow(ctx, `
		INSERT INTO assistant_webhooks (
			id, user_id, assistant_id, name, description,
			token_hash, token_ciphertext, token_prefix,
			enabled, disabled_by_admin, trigger_count,
			last_triggered_at, last_status, last_error,
			created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		RETURNING `+webhookSelectCols,
		wh.ID, wh.UserID, wh.AssistantID, wh.Name, wh.Description,
		wh.TokenHash, wh.TokenCiphertext, wh.TokenPrefix,
		wh.Enabled, wh.DisabledByAdmin, wh.TriggerCount,
		wh.LastTriggeredAt, wh.LastStatus, wh.LastError,
		wh.CreatedAt, wh.UpdatedAt,
	))
}

func (r *WebhookRepository) Update(ctx context.Context, wh webhook.Webhook) (webhook.Webhook, error) {
	return scanWebhook(r.db.Pool.QueryRow(ctx, `
		UPDATE assistant_webhooks
		SET name = $3,
		    description = $4,
		    enabled = $5,
		    updated_at = $6
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
		RETURNING `+webhookSelectCols,
		wh.ID, wh.UserID, wh.Name, wh.Description, wh.Enabled, wh.UpdatedAt,
	))
}

func (r *WebhookRepository) RotateToken(
	ctx context.Context,
	userID, webhookID uuid.UUID,
	tokenHash string,
	tokenCiphertext []byte,
	tokenPrefix string,
	now time.Time,
) (webhook.Webhook, error) {
	return scanWebhook(r.db.Pool.QueryRow(ctx, `
		UPDATE assistant_webhooks
		SET token_hash = $3,
		    token_ciphertext = $4,
		    token_prefix = $5,
		    updated_at = $6
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
		RETURNING `+webhookSelectCols,
		webhookID, userID, tokenHash, tokenCiphertext, tokenPrefix, now,
	))
}

func (r *WebhookRepository) SoftDelete(ctx context.Context, userID, webhookID uuid.UUID, now time.Time) error {
	tag, err := r.db.Pool.Exec(ctx, `
		UPDATE assistant_webhooks
		SET deleted_at = $3, updated_at = $3
		WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL
	`, webhookID, userID, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *WebhookRepository) RecordDelivery(ctx context.Context, webhookID uuid.UUID, status, errMsg string, triggeredAt time.Time) error {
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE assistant_webhooks
		SET trigger_count = trigger_count + 1,
		    last_triggered_at = $2,
		    last_status = $3,
		    last_error = $4,
		    updated_at = $2
		WHERE id = $1 AND deleted_at IS NULL
	`, webhookID, triggeredAt, status, errMsg)
	return err
}

func (r *WebhookRepository) AdminList(ctx context.Context, filter webhook.AdminListFilter) ([]webhook.AdminWebhook, int, error) {
	where := []string{"w.deleted_at IS NULL", "a.deleted_at IS NULL"}
	args := []any{}
	idx := 1

	if q := strings.TrimSpace(filter.Query); q != "" {
		like := "%" + q + "%"
		where = append(where, fmt.Sprintf("(w.name ILIKE $%d OR a.name ILIKE $%d OR u.display_name ILIKE $%d OR u.email ILIKE $%d OR u.username ILIKE $%d)", idx, idx, idx, idx, idx))
		args = append(args, like)
		idx++
	}
	switch strings.TrimSpace(filter.Status) {
	case "active":
		where = append(where, "w.enabled = TRUE AND w.disabled_by_admin = FALSE")
	case "disabled":
		where = append(where, "w.enabled = FALSE AND w.disabled_by_admin = FALSE")
	case "admin_disabled":
		where = append(where, "w.disabled_by_admin = TRUE")
	}

	whereClause := "WHERE " + strings.Join(where, " AND ")

	var total int
	countSQL := `
		SELECT COUNT(*)
		FROM assistant_webhooks w
		JOIN users u ON u.id = w.user_id
		JOIN assistants a ON a.id = w.assistant_id
	` + whereClause
	if err := r.db.Pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	listSQL := fmt.Sprintf(`
		SELECT w.id, w.user_id, u.email, u.username, u.display_name,
		       w.assistant_id, a.name, w.name, w.description, w.token_prefix,
		       w.enabled, w.disabled_by_admin, w.trigger_count,
		       w.last_triggered_at, w.last_status, w.last_error,
		       w.created_at, w.updated_at
		FROM assistant_webhooks w
		JOIN users u ON u.id = w.user_id
		JOIN assistants a ON a.id = w.assistant_id
		%s
		ORDER BY w.created_at DESC
		LIMIT $%d OFFSET $%d
	`, whereClause, idx, idx+1)
	args = append(args, filter.Limit, filter.Offset)

	rows, err := r.db.Pool.Query(ctx, listSQL, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []webhook.AdminWebhook
	for rows.Next() {
		item, err := scanAdminWebhook(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, item)
	}
	return out, total, rows.Err()
}

func (r *WebhookRepository) AdminSetDisabled(ctx context.Context, webhookID uuid.UUID, disabled bool, now time.Time) (webhook.AdminWebhook, error) {
	tag, err := r.db.Pool.Exec(ctx, `
		UPDATE assistant_webhooks
		SET disabled_by_admin = $2, updated_at = $3
		WHERE id = $1 AND deleted_at IS NULL
	`, webhookID, disabled, now)
	if err != nil {
		return webhook.AdminWebhook{}, err
	}
	if tag.RowsAffected() == 0 {
		return webhook.AdminWebhook{}, domain.ErrNotFound
	}
	return r.GetAdminByID(ctx, webhookID)
}

func (r *WebhookRepository) AdminSoftDelete(ctx context.Context, webhookID uuid.UUID, now time.Time) error {
	tag, err := r.db.Pool.Exec(ctx, `
		UPDATE assistant_webhooks
		SET deleted_at = $2, updated_at = $2
		WHERE id = $1 AND deleted_at IS NULL
	`, webhookID, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}
