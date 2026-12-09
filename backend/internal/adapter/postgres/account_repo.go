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

const userSelectCols = `id, email, username, password_hash, display_name, avatar_asset_id, status, email_verified_at, totp_secret_enc, totp_enabled, totp_recovery_hashes, settings, created_at, updated_at`
const adminSelectCols = `id, email, username, password_hash, display_name, role, status, totp_secret_enc, totp_enabled, totp_recovery_hashes, created_at, updated_at`

// AccountRepository implements account.Repository backed by PostgreSQL.
type AccountRepository struct {
	db *DB
}

// NewAccountRepository creates an AccountRepository.
func NewAccountRepository(db *DB) *AccountRepository {
	return &AccountRepository{db: db}
}

func (r *AccountRepository) CreateUser(ctx context.Context, user account.User) (account.User, error) {
	settingsJSON, err := json.Marshal(user.Settings)
	if err != nil {
		return account.User{}, err
	}
	var out account.User
	err = r.db.WithTx(ctx, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `
			INSERT INTO users (id, email, username, password_hash, display_name, status, email_verified_at, settings, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			RETURNING `+userSelectCols,
			user.ID, user.Email, user.Username, user.PasswordHash, user.DisplayName, user.Status, user.EmailVerifiedAt, settingsJSON, user.CreatedAt, user.UpdatedAt,
		)
		scanned, scanErr := r.scanUser(row)
		if scanErr != nil {
			var pgErr *pgconn.PgError
			if errors.As(scanErr, &pgErr) && pgErr.Code == "23505" {
				return domain.ErrConflict
			}
			return fmt.Errorf("insert user: %w", scanErr)
		}
		out = scanned
		if _, err := tx.Exec(ctx, `INSERT INTO credit_accounts (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, out.ID); err != nil {
			return fmt.Errorf("create credit account: %w", err)
		}
		return nil
	})
	return out, err
}

func (r *AccountRepository) GetUserByID(ctx context.Context, id uuid.UUID) (account.User, error) {
	return r.scanUser(r.db.Pool.QueryRow(ctx, `SELECT `+userSelectCols+` FROM users WHERE id = $1`, id))
}

func (r *AccountRepository) GetUserByEmailOrUsername(ctx context.Context, identifier string) (account.User, error) {
	return r.scanUser(r.db.Pool.QueryRow(ctx, `
		SELECT `+userSelectCols+`
		FROM users
		WHERE deleted_at IS NULL AND (lower(email) = $1 OR lower(username) = $1)
		LIMIT 1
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
		RETURNING `+userSelectCols,
		userID, displayName, avatarAssetID, settingsJSON,
	))
}

func (r *AccountRepository) ListUsers(ctx context.Context, query string, limit, offset int) ([]account.User, int, error) {
	like := "%" + query + "%"
	var total int
	if err := r.db.Pool.QueryRow(ctx, `
		SELECT count(*) FROM users
		WHERE deleted_at IS NULL AND ($1 = '' OR email ILIKE $2 OR username ILIKE $2 OR display_name ILIKE $2)
	`, query, like).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT `+userSelectCols+`
		FROM users
		WHERE deleted_at IS NULL AND ($1 = '' OR email ILIKE $2 OR username ILIKE $2 OR display_name ILIKE $2)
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

func (r *AccountRepository) AdminUpdateUserStatus(ctx context.Context, userID uuid.UUID, status string) (account.User, error) {
	return r.scanUser(r.db.Pool.QueryRow(ctx, `
		UPDATE users
		SET status = $2, updated_at = now()
		WHERE id = $1
		RETURNING `+userSelectCols,
		userID, status,
	))
}

func (r *AccountRepository) GetOrInitLocalDBKey(ctx context.Context, userID uuid.UUID, candidateEnc []byte) ([]byte, error) {
	var stored []byte
	err := r.db.Pool.QueryRow(ctx, `
		UPDATE users
		SET local_db_key_enc = COALESCE(local_db_key_enc, $2)
		WHERE id = $1
		RETURNING local_db_key_enc
	`, userID, candidateEnc).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get or init local db key: %w", err)
	}
	return stored, nil
}

func (r *AccountRepository) UpdateUserPassword(ctx context.Context, userID uuid.UUID, passwordHash string) error {
	tag, err := r.db.Pool.Exec(ctx, `UPDATE users SET password_hash = $2, updated_at = now() WHERE id = $1`, userID, passwordHash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *AccountRepository) MarkUserEmailVerified(ctx context.Context, userID uuid.UUID, verifiedAt time.Time) (account.User, error) {
	return r.scanUser(r.db.Pool.QueryRow(ctx, `
		UPDATE users
		SET email_verified_at = COALESCE(email_verified_at, $2), updated_at = now()
		WHERE id = $1
		RETURNING `+userSelectCols,
		userID, verifiedAt,
	))
}

func (r *AccountRepository) UpdateUserTOTP(ctx context.Context, userID uuid.UUID, secretEnc []byte, enabled bool, recoveryHashes []string) error {
	if recoveryHashes == nil {
		recoveryHashes = []string{}
	}
	recJSON, err := json.Marshal(recoveryHashes)
	if err != nil {
		return err
	}
	_, err = r.db.Pool.Exec(ctx, `
		UPDATE users
		SET totp_secret_enc = $2, totp_enabled = $3, totp_recovery_hashes = $4::jsonb, updated_at = now()
		WHERE id = $1
	`, userID, secretEnc, enabled, recJSON)
	return err
}

func (r *AccountRepository) SoftDeleteUser(ctx context.Context, userID uuid.UUID, anonymizedEmail, anonymizedUsername string, deletedAt time.Time) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM user_oauth_identities WHERE user_id = $1`, userID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM account_verification_tokens WHERE user_id = $1`, userID)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE users
			SET email = $2,
			    username = $3,
			    display_name = 'Deleted User',
			    password_hash = '',
			    totp_secret_enc = NULL,
			    totp_enabled = FALSE,
			    totp_recovery_hashes = '[]'::jsonb,
			    status = 'deleted',
			    deleted_at = $4,
			    updated_at = $4
			WHERE id = $1
		`, userID, anonymizedEmail, anonymizedUsername, deletedAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
}

// ===== Verification & Reset Tokens =====

func (r *AccountRepository) CreateVerificationToken(ctx context.Context, tok account.VerificationToken) error {
	_, err := r.db.Pool.Exec(ctx, `
		INSERT INTO account_verification_tokens (id, user_id, purpose, token_hash, expires_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, tok.ID, tok.UserID, tok.Purpose, tok.TokenHash, tok.ExpiresAt, tok.CreatedAt)
	return err
}

func (r *AccountRepository) ConsumeVerificationToken(ctx context.Context, userID uuid.UUID, purpose, tokenHash string, now time.Time) error {
	tag, err := r.db.Pool.Exec(ctx, `
		UPDATE account_verification_tokens
		SET used_at = $4
		WHERE user_id = $1 AND purpose = $2 AND token_hash = $3 AND used_at IS NULL AND expires_at > $4
	`, userID, purpose, tokenHash, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ===== OAuth2 Identities =====

func (r *AccountRepository) GetUserByOAuth(ctx context.Context, provider, providerUserID string) (account.User, error) {
	return r.scanUser(r.db.Pool.QueryRow(ctx, `
		SELECT u.id, u.email, u.username, u.password_hash, u.display_name, u.avatar_asset_id, u.status,
		       u.email_verified_at, u.totp_secret_enc, u.totp_enabled, u.totp_recovery_hashes,
		       u.settings, u.created_at, u.updated_at
		FROM user_oauth_identities oi
		JOIN users u ON u.id = oi.user_id
		WHERE oi.provider = $1 AND oi.provider_user_id = $2 AND u.deleted_at IS NULL
		LIMIT 1
	`, provider, providerUserID))
}

func (r *AccountRepository) UpsertOAuthIdentity(ctx context.Context, ident account.OAuthIdentity) error {
	_, err := r.db.Pool.Exec(ctx, `
		INSERT INTO user_oauth_identities (id, user_id, provider, provider_user_id, provider_username, provider_email, avatar_url, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (provider, provider_user_id) DO UPDATE
		SET provider_username = EXCLUDED.provider_username,
		    provider_email = EXCLUDED.provider_email,
		    avatar_url = EXCLUDED.avatar_url,
		    updated_at = EXCLUDED.updated_at
	`, ident.ID, ident.UserID, ident.Provider, ident.ProviderUserID, ident.ProviderUsername, ident.ProviderEmail, ident.AvatarURL, ident.CreatedAt, ident.UpdatedAt)
	return err
}

func (r *AccountRepository) ListOAuthIdentities(ctx context.Context, userID uuid.UUID) ([]account.OAuthIdentity, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, provider, provider_user_id, provider_username, provider_email, avatar_url, created_at, updated_at
		FROM user_oauth_identities
		WHERE user_id = $1
		ORDER BY created_at ASC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]account.OAuthIdentity, 0)
	for rows.Next() {
		var ident account.OAuthIdentity
		if err := rows.Scan(&ident.ID, &ident.UserID, &ident.Provider, &ident.ProviderUserID, &ident.ProviderUsername, &ident.ProviderEmail, &ident.AvatarURL, &ident.CreatedAt, &ident.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, ident)
	}
	return out, rows.Err()
}

func (r *AccountRepository) DeleteOAuthIdentity(ctx context.Context, userID uuid.UUID, provider string) error {
	tag, err := r.db.Pool.Exec(ctx, `DELETE FROM user_oauth_identities WHERE user_id = $1 AND provider = $2`, userID, provider)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// ===== End-User Sessions & Push Tokens =====

func (r *AccountRepository) CreateSession(ctx context.Context, s account.Session) error {
	_, err := r.db.Pool.Exec(ctx, `
		INSERT INTO user_sessions (id, user_id, device_id, device_name, platform, push_token, refresh_token_hash, expires_at, last_seen_at, created_at)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), $7, $8, $9, $10)
	`, s.ID, s.UserID, s.DeviceID, s.DeviceName, s.Platform, s.PushToken, s.RefreshTokenHash, s.ExpiresAt, s.LastSeenAt, s.CreatedAt)
	return err
}

func (r *AccountRepository) GetSessionUserState(ctx context.Context, userID, sessionID uuid.UUID) (status string, err error) {
	err = r.db.Pool.QueryRow(ctx, `
		SELECT u.status
		FROM user_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = $1 AND s.user_id = $2 AND s.revoked_at IS NULL AND s.expires_at > now() AND u.deleted_at IS NULL
	`, sessionID, userID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrUnauthorized
	}
	return status, err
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

func (r *AccountRepository) ListActiveUserSessions(ctx context.Context, userID uuid.UUID) ([]account.Session, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, user_id, device_id, device_name, platform, COALESCE(push_token, ''), refresh_token_hash, expires_at, revoked_at, last_seen_at, created_at
		FROM user_sessions
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > now()
		ORDER BY last_seen_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]account.Session, 0)
	for rows.Next() {
		var s account.Session
		if err := rows.Scan(&s.ID, &s.UserID, &s.DeviceID, &s.DeviceName, &s.Platform, &s.PushToken, &s.RefreshTokenHash, &s.ExpiresAt, &s.RevokedAt, &s.LastSeenAt, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *AccountRepository) RevokeAllUserSessions(ctx context.Context, userID uuid.UUID, exceptSessionID *uuid.UUID) error {
	if exceptSessionID != nil {
		_, err := r.db.Pool.Exec(ctx, `
			UPDATE user_sessions SET revoked_at = now()
			WHERE user_id = $1 AND id <> $2 AND revoked_at IS NULL
		`, userID, *exceptSessionID)
		return err
	}
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE user_sessions SET revoked_at = now()
		WHERE user_id = $1 AND revoked_at IS NULL
	`, userID)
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

// ===== Isolated Admin Accounts & Admin Sessions =====

func (r *AccountRepository) CreateAdmin(ctx context.Context, admin account.Admin) (account.Admin, error) {
	out, err := r.scanAdmin(r.db.Pool.QueryRow(ctx, `
		INSERT INTO admins (id, email, username, password_hash, display_name, role, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING `+adminSelectCols,
		admin.ID, admin.Email, admin.Username, admin.PasswordHash, admin.DisplayName, admin.Role, admin.Status, admin.CreatedAt, admin.UpdatedAt,
	))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return account.Admin{}, domain.ErrConflict
		}
		return account.Admin{}, err
	}
	return out, nil
}

func (r *AccountRepository) GetAdminByID(ctx context.Context, id uuid.UUID) (account.Admin, error) {
	return r.scanAdmin(r.db.Pool.QueryRow(ctx, `SELECT `+adminSelectCols+` FROM admins WHERE id = $1`, id))
}

func (r *AccountRepository) GetAdminByEmailOrUsername(ctx context.Context, identifier string) (account.Admin, error) {
	return r.scanAdmin(r.db.Pool.QueryRow(ctx, `
		SELECT `+adminSelectCols+`
		FROM admins WHERE lower(email) = $1 OR lower(username) = $1 LIMIT 1
	`, identifier))
}

func (r *AccountRepository) ListAdmins(ctx context.Context, query string, limit, offset int) ([]account.Admin, int, error) {
	like := "%" + query + "%"
	var total int
	if err := r.db.Pool.QueryRow(ctx, `
		SELECT count(*) FROM admins
		WHERE ($1 = '' OR email ILIKE $2 OR username ILIKE $2 OR display_name ILIKE $2)
	`, query, like).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT `+adminSelectCols+`
		FROM admins
		WHERE ($1 = '' OR email ILIKE $2 OR username ILIKE $2 OR display_name ILIKE $2)
		ORDER BY created_at DESC
		LIMIT $3 OFFSET $4
	`, query, like, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []account.Admin
	for rows.Next() {
		a, err := r.scanAdmin(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, a)
	}
	return out, total, rows.Err()
}

func (r *AccountRepository) UpdateAdmin(ctx context.Context, adminID uuid.UUID, displayName, role, status *string) (account.Admin, error) {
	return r.scanAdmin(r.db.Pool.QueryRow(ctx, `
		UPDATE admins
		SET display_name = COALESCE($2, display_name),
		    role = COALESCE($3, role),
		    status = COALESCE($4, status),
		    updated_at = now()
		WHERE id = $1
		RETURNING `+adminSelectCols,
		adminID, displayName, role, status,
	))
}

func (r *AccountRepository) UpdateAdminPassword(ctx context.Context, adminID uuid.UUID, passwordHash string) error {
	tag, err := r.db.Pool.Exec(ctx, `UPDATE admins SET password_hash = $2, updated_at = now() WHERE id = $1`, adminID, passwordHash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (r *AccountRepository) UpdateAdminTOTP(ctx context.Context, adminID uuid.UUID, secretEnc []byte, enabled bool, recoveryHashes []string) error {
	if recoveryHashes == nil {
		recoveryHashes = []string{}
	}
	recJSON, err := json.Marshal(recoveryHashes)
	if err != nil {
		return err
	}
	_, err = r.db.Pool.Exec(ctx, `
		UPDATE admins
		SET totp_secret_enc = $2, totp_enabled = $3, totp_recovery_hashes = $4::jsonb, updated_at = now()
		WHERE id = $1
	`, adminID, secretEnc, enabled, recJSON)
	return err
}

func (r *AccountRepository) CreateAdminSession(ctx context.Context, s account.AdminSession) error {
	_, err := r.db.Pool.Exec(ctx, `
		INSERT INTO admin_sessions (id, admin_id, device_id, device_name, ip_address, user_agent, refresh_token_hash, expires_at, last_seen_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, s.ID, s.AdminID, s.DeviceID, s.DeviceName, s.IPAddress, s.UserAgent, s.RefreshTokenHash, s.ExpiresAt, s.LastSeenAt, s.CreatedAt)
	return err
}

func (r *AccountRepository) GetAdminSessionState(ctx context.Context, adminID, sessionID uuid.UUID) (role, status string, err error) {
	err = r.db.Pool.QueryRow(ctx, `
		SELECT a.role, a.status
		FROM admin_sessions s JOIN admins a ON a.id = s.admin_id
		WHERE s.id = $1 AND s.admin_id = $2 AND s.revoked_at IS NULL AND s.expires_at > now()
	`, sessionID, adminID).Scan(&role, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", domain.ErrUnauthorized
	}
	return role, status, err
}

func (r *AccountRepository) GetAdminSessionByRefreshHash(ctx context.Context, hash string) (account.AdminSession, error) {
	var s account.AdminSession
	err := r.db.Pool.QueryRow(ctx, `
		SELECT id, admin_id, device_id, device_name, ip_address, user_agent, refresh_token_hash, expires_at, revoked_at, last_seen_at, created_at
		FROM admin_sessions WHERE refresh_token_hash = $1
	`, hash).Scan(&s.ID, &s.AdminID, &s.DeviceID, &s.DeviceName, &s.IPAddress, &s.UserAgent, &s.RefreshTokenHash, &s.ExpiresAt, &s.RevokedAt, &s.LastSeenAt, &s.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return account.AdminSession{}, domain.ErrNotFound
	}
	return s, err
}

func (r *AccountRepository) RotateAdminSessionRefresh(ctx context.Context, sessionID uuid.UUID, oldHash, newHash string, newExpiresAt time.Time) error {
	tag, err := r.db.Pool.Exec(ctx, `
		UPDATE admin_sessions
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

func (r *AccountRepository) RevokeAdminSession(ctx context.Context, sessionID, adminID uuid.UUID) error {
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE admin_sessions SET revoked_at = now() WHERE id = $1 AND admin_id = $2
	`, sessionID, adminID)
	return err
}

func (r *AccountRepository) ListActiveAdminSessions(ctx context.Context, adminID uuid.UUID) ([]account.AdminSession, error) {
	rows, err := r.db.Pool.Query(ctx, `
		SELECT id, admin_id, device_id, device_name, ip_address, user_agent, refresh_token_hash, expires_at, revoked_at, last_seen_at, created_at
		FROM admin_sessions
		WHERE admin_id = $1 AND revoked_at IS NULL AND expires_at > now()
		ORDER BY last_seen_at DESC
	`, adminID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]account.AdminSession, 0)
	for rows.Next() {
		var s account.AdminSession
		if err := rows.Scan(&s.ID, &s.AdminID, &s.DeviceID, &s.DeviceName, &s.IPAddress, &s.UserAgent, &s.RefreshTokenHash, &s.ExpiresAt, &s.RevokedAt, &s.LastSeenAt, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *AccountRepository) RevokeAllAdminSessions(ctx context.Context, adminID uuid.UUID, exceptSessionID *uuid.UUID) error {
	if exceptSessionID != nil {
		_, err := r.db.Pool.Exec(ctx, `
			UPDATE admin_sessions SET revoked_at = now()
			WHERE admin_id = $1 AND id <> $2 AND revoked_at IS NULL
		`, adminID, *exceptSessionID)
		return err
	}
	_, err := r.db.Pool.Exec(ctx, `
		UPDATE admin_sessions SET revoked_at = now()
		WHERE admin_id = $1 AND revoked_at IS NULL
	`, adminID)
	return err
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
	var rawRecovery []byte
	err := row.Scan(
		&u.ID, &u.Email, &u.Username, &u.PasswordHash, &u.DisplayName, &u.AvatarAssetID, &u.Status,
		&u.EmailVerifiedAt, &u.TOTPSecretEnc, &u.TOTPEnabled, &rawRecovery,
		&rawSettings, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return account.User{}, domain.ErrNotFound
	}
	if err != nil {
		return account.User{}, err
	}
	u.HasPassword = u.PasswordHash != ""
	u.EmailVerified = u.EmailVerifiedAt != nil
	_ = json.Unmarshal(rawSettings, &u.Settings)
	_ = json.Unmarshal(rawRecovery, &u.RecoveryHashes)
	return u, nil
}

func (r *AccountRepository) scanAdmin(row rowScanner) (account.Admin, error) {
	var a account.Admin
	var rawRecovery []byte
	err := row.Scan(
		&a.ID, &a.Email, &a.Username, &a.PasswordHash, &a.DisplayName, &a.Role, &a.Status,
		&a.TOTPSecretEnc, &a.TOTPEnabled, &rawRecovery, &a.CreatedAt, &a.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return account.Admin{}, domain.ErrNotFound
	}
	if err != nil {
		return account.Admin{}, err
	}
	_ = json.Unmarshal(rawRecovery, &a.RecoveryHashes)
	return a, nil
}
