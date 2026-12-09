-- +goose Up
ALTER TABLE users DROP COLUMN IF EXISTS invited_by_code;
DROP TABLE IF EXISTS invite_redemptions;
DROP TABLE IF EXISTS invite_codes;

-- +goose Down
CREATE TABLE IF NOT EXISTS invite_codes (
    id          UUID PRIMARY KEY,
    code        TEXT NOT NULL UNIQUE,
    created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
    note        TEXT NOT NULL DEFAULT '',
    max_uses    INT CHECK (max_uses IS NULL OR max_uses > 0),
    used_count  INT NOT NULL DEFAULT 0 CHECK (used_count >= 0),
    disabled    BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ
);
CREATE TABLE IF NOT EXISTS invite_redemptions (
    id             BIGSERIAL PRIMARY KEY,
    invite_code_id UUID NOT NULL REFERENCES invite_codes(id) ON DELETE CASCADE,
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    redeemed_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (invite_code_id, user_id)
);
ALTER TABLE users ADD COLUMN IF NOT EXISTS invited_by_code TEXT;
