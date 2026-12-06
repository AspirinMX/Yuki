package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

// AccountRepository implements account.Repository backed by PostgreSQL.
type AccountRepository struct {
	db *DB
}

// NewAccountRepository creates an AccountRepository.
func NewAccountRepository(db *DB) *AccountRepository {
	return &AccountRepository{db: db}
}

func (r *AccountRepository) RegisterWithInvite(ctx context.Context, user account.User, code string) (account.User, error) {
	settingsJSON, err := json.Marshal(user.Settings)
	if err != nil {
		return account.User{}, err
	}
	var out account.User
	err = r.db.WithTx(ctx, func(tx pgx.Tx) error {
		var inviteID uuid.UUID
		err := tx.QueryRow(ctx, `
			UPDATE invite_codes
			SET used_count = used_count + 1
			WHERE code = $1
			  AND NOT disabled AND deleted_at IS NULL
			  AND (expires_at IS NULL OR expires_at > now())
			  AND (max_uses IS NULL OR used_count < max_uses)
			RETURNING id
		`, code).Scan(&inviteID)
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrInviteInvalid
		}
		if err != nil {
			return fmt.Errorf("redeem invite code: %w", err)
		}

		var rawSettings []byte
		err = tx.QueryRow(ctx, `
			INSERT INTO users (id, email, username, password_hash, display_name, role, status, invited_by_code, settings, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			RETURNING id, email, username, password_hash, display_name, avatar_asset_id, role, status, COALESCE(invited_by_code, ''), settings, created_at, updated_at
		`, user.ID, user.Email, user.Username, user.PasswordHash, user.DisplayName, user.Role, user.Status, code, settingsJSON, user.CreatedAt, user.UpdatedAt).
			Scan(&out.ID, &out.Email, &out.Username, &out.PasswordHash, &out.DisplayName, &out.AvatarAssetID, &out.Role, &out.Status, &out.InvitedByCode, &rawSettings, &out.CreatedAt, &out.UpdatedAt)
		if err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				return domain.ErrConflict
			}
			return fmt.Errorf("insert user: %w", err)
		}
		_ = json.Unmarshal(rawSettings, &out.Settings)

		if _, err := tx.Exec(ctx, `
			INSERT INTO invite_redemptions (invite_code_id, user_id)
			VALUES ($1, $2)
		`, inviteID, out.ID); err != nil {
			return fmt.Errorf("insert invite redemption: %w", err)
		}
		return nil
	})
	return out, err
}

func (r *AccountRepository) GetUserByID(ctx context.Context, id uuid.UUID) (account.User, error) {
	return r.scanUser(r.db.Pool.QueryRow(ctx, `
		SELECT id, email, username, password_hash, display_name, avatar_asset_id, role, status, COALESCE(invited_by_code, ''), settings, created_at, updated_at
		FROM users WHERE id = $1
	`, id))
}

func (r *AccountRepository) GetUserByEmailOrUsername(ctx context.Context, identifier string) (account.User, error) {
	return r.scanUser(r.db.Pool.QueryRow(ctx, `
		SELECT id, email, username, password_hash, display_name, avatar_asset_id, role, status, COALESCE(invited_by_code, ''), settings, created_at, updated_at
		FROM users WHERE lower(email) = $1 OR lower(username) = $1 LIMIT 1
	`, identifier))
}

func (r *AccountRepository) UpdateUserProfile(ctx context.Context, userID uuid.UUID, displayName *string, avatarAssetID *uuid.UUID, settings *account.UserSettings) (account.User, error) {
	var settingsJSON []byte
	if settings != nil {
		b, err := json.Marshal(settings)
		if err != nil {
			return account.User{}, err
		}
		settingsJSON = b
	}
	return r.scanUser(r.db.Pool.QueryRow(ctx, `
		UPDATE users
		SET display_name = COALESCE($2, display_name),
		    avatar_asset_id = COALESCE($3, avatar_asset_id),
		    settings = COALESCE($4::jsonb, settings),
		    updated_at = now()
		WHERE id = $1
		RETURNING id, email, username, password_hash, display_name, avatar_asset_id, role, status, COALESCE(invited_by_code, ''), settings, created_at, updated_at
	`, userID, displayName, avatarAssetID, settingsJSON))
}

func (r *AccountRepository) ListUsers(ctx context.Context, query string, limit, offset int) ([]account.User, int, error) {
	like := "%" + query + "%"
	var total int
	if err := r.db.Pool.QueryRow(ctx, `
		SELECT count(*) FROM users
		WHERE ($1 = '' OR email ILIKE $2 OR username ILIKE $2 OR display_name ILIKE $2)
	`, query, like).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, email, username, password_hash, display_name, avatar_asset_id, role, status, COALESCE(invited_by_code, ''), settings, created_at, updated_at
		FROM users
		WHERE ($1 = '' OR email ILIKE $2 OR username ILIKE $2 OR display_name ILIKE $2)
		ORDER BY created_at DESC
		LIMIT $3 OFFSET $4
	`, query, like, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []account.User
	for rows.Next() {
		u, err := r.scanUser(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, u)
	}
	return out, total, rows.Err()
}

func (r *AccountRepository) AdminUpdateUser(ctx context.Context, userID uuid.UUID, role, status *string) (account.User, error) {
	return r.scanUser(r.db.Pool.QueryRow(ctx, `
		UPDATE users
		SET role = COALESCE($2, role),
		    status = COALESCE($3, status),
		    updated_at = now()
		WHERE id = $1
		RETURNING id, email, username, password_hash, display_name, avatar_asset_id, role, status, COALESCE(invited_by_code, ''), settings, created_at, updated_at
	`, userID, role, status))
}

func (r *AccountRepository) CreateSession(ctx context.Context, s account.Session) error {
	_, err := r.db.Pool.Exec(ctx, `
		INSERT INTO user_sessions (id, user_id, device_id, device_name, platform, push_token, refresh_token_hash, expires_at, last_seen_at, created_at)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8, $9, $10)
	`, s.ID, s.UserID, s.DeviceID, s.DeviceName, s.Platform, s.PushToken, s.RefreshTokenHash, s.ExpiresAt, s.LastSeenAt, s.CreatedAt)
	return err
}

func (r *AccountRepository) GetSessionUserState(ctx context.Context, userID, sessionID uuid.UUID) (role, status string, err error) {
	err = r.db.Pool.QueryRow(ctx, `
		SELECT u.role, u.status
		FROM user_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = $1 AND s.user_id = $2 AND s.revoked_at IS NULL AND s.expires_at > now()
	`, sessionID, userID).Scan(&role, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", domain.ErrUnauthorized
	}
	return role, status, err
}

func (r *AccountRepository) GetSessionByRefreshHash(ctx context.Context, hash string) (account.Session, error) {
	var s account.Session
	err := r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, device_id, device_name, platform, COALESCE(push_token, ''), refresh_token_hash, expires_at, revoked_at, last_seen_at, created_at
		FROM user_sessions WHERE refresh_token_hash = $1
	`, hash).Scan(&s.ID, &s.UserID, &s.DeviceID, &s.DeviceName, &s.Platform, &s.PushToken, &s.RefreshTokenHash, &s.ExpiresAt, &s.RevokedAt, &s.LastSeenAt, &s.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return account.Session{}, domain.ErrNotFound
	}
	return s, err
}

func (r *AccountRepository) RotateSessionRefresh(ctx context.Context, sessionID uuid.UUID, oldHash, newHash string, newExpiresAt time.Time) error {
	tag, err := r.db.Pool.Exec(ctx, `
		UPDATE user_sessions
		SET refresh_token_hash = $3, expires_at = $4, last_seen_at = now()
		WHERE id = $1 AND refresh_token_hash = $2 AND revoked_at IS NULL
	`, sessionID, oldHash, newHash, newExpiresAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrUnauthorized
	}
	return nil
}

func (r *AccountRepository) RevokeSession(ctx context.Context, sessionID, userID uuid.UUID) error {
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE user_sessions SET revoked_at = now() WHERE id = $1 AND user_id = $2
	`, sessionID, userID)
	return err
}

func (r *AccountRepository) UpsertDevicePushToken(ctx context.Context, userID uuid.UUID, deviceID, pushToken string) error {
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE user_sessions
		SET push_token = NULLIF($3, ''), last_seen_at = now()
		WHERE user_id = $1 AND device_id = $2 AND revoked_at IS NULL
	`, userID, deviceID, pushToken)
	return err
}

func (r *AccountRepository) ListActivePushTokens(ctx context.Context, userID uuid.UUID) ([]string, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT DISTINCT push_token FROM user_sessions
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > now() AND push_token IS NOT NULL AND push_token <> ''
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tokens []string
	for rows.Next() {
		var tok string
		if err := rows.Scan(&tok); err != nil {
			return nil, err
		}
		tokens = append(tokens, tok)
	}
	return tokens, rows.Err()
}

func (r *AccountRepository) CreateInviteCodes(ctx context.Context, codes []account.InviteCode) ([]account.InviteCode, error) {
	out := make([]account.InviteCode, 0, len(codes))
	err := r.db.WithTx(ctx, func(tx pgx.Tx) error {
		for _, c := range codes {
			var inserted account.InviteCode
			err := tx.QueryRow(ctx, `
				INSERT INTO invite_codes (id, code, created_by, note, max_uses, expires_at, created_at)
				VALUES ($1, $2, $3, $4, $5, $6, $7)
				RETURNING id, code, created_by, note, max_uses, used_count, disabled, expires_at, created_at
			`, c.ID, c.Code, c.CreatedBy, c.Note, c.MaxUses, c.ExpiresAt, c.CreatedAt).
				Scan(&inserted.ID, &inserted.Code, &inserted.CreatedBy, &inserted.Note, &inserted.MaxUses, &inserted.UsedCount, &inserted.Disabled, &inserted.ExpiresAt, &inserted.CreatedAt)
			if err != nil {
				var pgErr *pgconn.PgError
				if errors.As(err, &pgErr) && pgErr.Code == "23505" {
					return domain.ErrConflict
				}
				return err
			}
			out = append(out, inserted)
		}
		return nil
	})
	return out, err
}

func (r *AccountRepository) ListInviteCodes(ctx context.Context, limit, offset int) ([]account.InviteCode, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, code, created_by, note, max_uses, used_count, disabled, expires_at, created_at
		FROM invite_codes WHERE deleted_at IS NULL
		ORDER BY created_at DESC
		LIMIT $1 OFFSET $2
	`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []account.InviteCode
	for rows.Next() {
		var c account.InviteCode
		if err := rows.Scan(&c.ID, &c.Code, &c.CreatedBy, &c.Note, &c.MaxUses, &c.UsedCount, &c.Disabled, &c.ExpiresAt, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *AccountRepository) GetInviteCode(ctx context.Context, codeID uuid.UUID) (account.InviteCode, []account.InviteRedemption, error) {
	var c account.InviteCode
	err := r.db.Pool.QueryRow(ctx, `
		SELECT id, code, created_by, note, max_uses, used_count, disabled, expires_at, created_at
		FROM invite_codes WHERE id = $1 AND deleted_at IS NULL
	`, codeID).Scan(&c.ID, &c.Code, &c.CreatedBy, &c.Note, &c.MaxUses, &c.UsedCount, &c.Disabled, &c.ExpiresAt, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return account.InviteCode{}, nil, domain.ErrNotFound
	}
	if err != nil {
		return account.InviteCode{}, nil, err
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT ir.id, ir.invite_code_id, ir.user_id, u.username, u.email, ir.redeemed_at
		FROM invite_redemptions ir
		JOIN users u ON u.id = ir.user_id
		WHERE ir.invite_code_id = $1
		ORDER BY ir.redeemed_at DESC
	`, codeID)
	if err != nil {
		return c, nil, err
	}
	defer rows.Close()
	var redemptions []account.InviteRedemption
	for rows.Next() {
		var rd account.InviteRedemption
		if err := rows.Scan(&rd.ID, &rd.InviteCodeID, &rd.UserID, &rd.Username, &rd.Email, &rd.RedeemedAt); err != nil {
			return c, nil, err
		}
		redemptions = append(redemptions, rd)
	}
	return c, redemptions, rows.Err()
}

func (r *AccountRepository) UpdateInviteCode(ctx context.Context, codeID uuid.UUID, disabled *bool, maxUses *int, expiresAt *time.Time, note *string) (account.InviteCode, error) {
	var c account.InviteCode
	err := r.db.Pool.QueryRow(ctx, `
		UPDATE invite_codes
		SET disabled = COALESCE($2, disabled),
		    max_uses = COALESCE($3, max_uses),
		    expires_at = COALESCE($4, expires_at),
		    note = COALESCE($5, note)
		WHERE id = $1 AND deleted_at IS NULL
		RETURNING id, code, created_by, note, max_uses, used_count, disabled, expires_at, created_at
	`, codeID, disabled, maxUses, expiresAt, note).
		Scan(&c.ID, &c.Code, &c.CreatedBy, &c.Note, &c.MaxUses, &c.UsedCount, &c.Disabled, &c.ExpiresAt, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return account.InviteCode{}, domain.ErrNotFound
	}
	return c, err
}

func (r *AccountRepository) DeleteInviteCode(ctx context.Context, codeID uuid.UUID) error {
	tag, err := r.db.Pool.Exec(ctx, `UPDATE invite_codes SET deleted_at = COALESCE(deleted_at, now()) WHERE id = $1 AND deleted_at IS NULL`, codeID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *AccountRepository) ListSettings(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := r.db.Pool.Query(ctx, `SELECT key, value FROM system_settings ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]json.RawMessage)
	for rows.Next() {
		var k string
		var v []byte
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = json.RawMessage(v)
	}
	return out, rows.Err()
}

func (r *AccountRepository) UpsertSettings(ctx context.Context, updates map[string]json.RawMessage, updatedBy uuid.UUID) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		for k, v := range updates {
			if _, err := tx.Exec(ctx, `
				INSERT INTO system_settings (key, value, updated_by, updated_at)
				VALUES ($1, $2::jsonb, $3, now())
				ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now()
			`, k, []byte(v), updatedBy); err != nil {
				return err
			}
		}
		return nil
	})
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (r *AccountRepository) scanUser(row rowScanner) (account.User, error) {
	var u account.User
	var rawSettings []byte
	err := row.Scan(&u.ID, &u.Email, &u.Username, &u.PasswordHash, &u.DisplayName, &u.AvatarAssetID, &u.Role, &u.Status, &u.InvitedByCode, &rawSettings, &u.CreatedAt, &u.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return account.User{}, domain.ErrNotFound
	}
	if err != nil {
		return account.User{}, err
	}
	_ = json.Unmarshal(rawSettings, &u.Settings)
	return u, nil
}
