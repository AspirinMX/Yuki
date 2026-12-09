-- +goose Up
-- Add account security & identity features:
-- 1. Email verification, TOTP 2FA + recovery codes, and account deletion support on users/admins.
-- 2. OAuth2 external identities (GitHub, LinuxDo).
-- 3. Hashed single-use verification & password reset tokens.

ALTER TABLE users
    ADD COLUMN IF NOT EXISTS email_verified_at    TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS totp_secret_enc      BYTEA,
    ADD COLUMN IF NOT EXISTS totp_enabled         BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS totp_recovery_hashes JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS deleted_at           TIMESTAMPTZ;

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_status_check;
ALTER TABLE users
    ADD CONSTRAINT users_status_check
    CHECK (status IN ('active', 'suspended', 'deleted'));

ALTER TABLE admins
    ADD COLUMN IF NOT EXISTS totp_secret_enc      BYTEA,
    ADD COLUMN IF NOT EXISTS totp_enabled         BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS totp_recovery_hashes JSONB NOT NULL DEFAULT '[]'::jsonb;

CREATE TABLE IF NOT EXISTS user_oauth_identities (
    id                UUID PRIMARY KEY,
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    provider          TEXT NOT NULL CHECK (provider IN ('github', 'linuxdo')),
    provider_user_id  TEXT NOT NULL,
    provider_username TEXT NOT NULL DEFAULT '',
    provider_email    TEXT NOT NULL DEFAULT '',
    avatar_url        TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (provider, provider_user_id)
);

CREATE INDEX IF NOT EXISTS idx_user_oauth_identities_user ON user_oauth_identities (user_id);

CREATE TABLE IF NOT EXISTS account_verification_tokens (
    id         UUID PRIMARY KEY,
    user_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    purpose    TEXT NOT NULL CHECK (purpose IN ('email_verify', 'password_reset')),
    token_hash TEXT NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at    TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_account_verif_user_purpose ON account_verification_tokens (user_id, purpose);

-- +goose Down
DROP TABLE IF EXISTS account_verification_tokens;
DROP TABLE IF EXISTS user_oauth_identities;
ALTER TABLE admins
    DROP COLUMN IF EXISTS totp_recovery_hashes,
    DROP COLUMN IF EXISTS totp_enabled,
    DROP COLUMN IF EXISTS totp_secret_enc;
ALTER TABLE users
    DROP COLUMN IF EXISTS deleted_at,
    DROP COLUMN IF EXISTS totp_recovery_hashes,
    DROP COLUMN IF EXISTS totp_enabled,
    DROP COLUMN IF EXISTS totp_secret_enc,
    DROP COLUMN IF EXISTS email_verified_at;
