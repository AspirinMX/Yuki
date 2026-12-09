-- +goose Up
-- Separate administrator accounts and sessions into dedicated tables completely
-- isolated from end-user accounts (`users` / `user_sessions`).

CREATE TABLE IF NOT EXISTS admins (
    id            UUID PRIMARY KEY,
    email         TEXT NOT NULL UNIQUE,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    display_name  TEXT NOT NULL DEFAULT '',
    role          TEXT NOT NULL DEFAULT 'admin' CHECK (role IN ('super_admin', 'admin')),
    status        TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS admin_sessions (
    id                 UUID PRIMARY KEY,
    admin_id           UUID NOT NULL REFERENCES admins(id) ON DELETE CASCADE,
    device_id          TEXT NOT NULL DEFAULT '',
    device_name        TEXT NOT NULL DEFAULT '',
    ip_address         TEXT NOT NULL DEFAULT '',
    user_agent         TEXT NOT NULL DEFAULT '',
    refresh_token_hash TEXT NOT NULL UNIQUE,
    expires_at         TIMESTAMPTZ NOT NULL,
    revoked_at         TIMESTAMPTZ,
    last_seen_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_admin_sessions_admin ON admin_sessions (admin_id, revoked_at);

-- Migrate any legacy admin rows out of users into admins before dropping users.role.
INSERT INTO admins (id, email, username, password_hash, display_name, role, status, created_at, updated_at)
SELECT id, email, username, password_hash, display_name, 'super_admin', status, created_at, updated_at
FROM users
WHERE role = 'admin'
ON CONFLICT DO NOTHING;

-- Re-point admin-authored actor/creator foreign keys to admins(id).
ALTER TABLE system_settings DROP CONSTRAINT IF EXISTS system_settings_updated_by_fkey;
UPDATE system_settings SET updated_by = NULL WHERE updated_by IS NOT NULL AND updated_by NOT IN (SELECT id FROM admins);
ALTER TABLE system_settings
    ADD CONSTRAINT system_settings_updated_by_fkey
    FOREIGN KEY (updated_by) REFERENCES admins(id) ON DELETE SET NULL;

ALTER TABLE risk_policies DROP CONSTRAINT IF EXISTS risk_policies_created_by_fkey;
UPDATE risk_policies SET created_by = NULL WHERE created_by IS NOT NULL AND created_by NOT IN (SELECT id FROM admins);
ALTER TABLE risk_policies
    ADD CONSTRAINT risk_policies_created_by_fkey
    FOREIGN KEY (created_by) REFERENCES admins(id) ON DELETE SET NULL;

ALTER TABLE credit_price_books DROP CONSTRAINT IF EXISTS credit_price_books_created_by_fkey;
UPDATE credit_price_books SET created_by = NULL WHERE created_by IS NOT NULL AND created_by NOT IN (SELECT id FROM admins);
ALTER TABLE credit_price_books
    ADD CONSTRAINT credit_price_books_created_by_fkey
    FOREIGN KEY (created_by) REFERENCES admins(id) ON DELETE SET NULL;

ALTER TABLE credit_ledger_entries DROP CONSTRAINT IF EXISTS credit_ledger_entries_actor_id_fkey;
UPDATE credit_ledger_entries SET actor_id = NULL WHERE actor_id IS NOT NULL AND actor_id NOT IN (SELECT id FROM admins);
ALTER TABLE credit_ledger_entries
    ADD CONSTRAINT credit_ledger_entries_actor_id_fkey
    FOREIGN KEY (actor_id) REFERENCES admins(id) ON DELETE SET NULL;

-- Remove legacy admin rows from users (if any) and drop users.role column so
-- end-user accounts can never carry an admin role.
DELETE FROM user_sessions WHERE platform = 'admin_web' OR user_id IN (SELECT id FROM admins);
DELETE FROM users WHERE role = 'admin' AND id IN (SELECT id FROM admins);
ALTER TABLE users DROP COLUMN IF EXISTS role;

ALTER TABLE user_sessions DROP CONSTRAINT IF EXISTS user_sessions_platform_check;
ALTER TABLE user_sessions
    ADD CONSTRAINT user_sessions_platform_check
    CHECK (platform IN ('ios', 'android', 'web'));

-- +goose Down
ALTER TABLE user_sessions DROP CONSTRAINT IF EXISTS user_sessions_platform_check;
ALTER TABLE user_sessions
    ADD CONSTRAINT user_sessions_platform_check
    CHECK (platform IN ('ios', 'android', 'web', 'admin_web'));

ALTER TABLE users ADD COLUMN IF NOT EXISTS role TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin'));
DROP TABLE IF EXISTS admin_sessions;
DROP TABLE IF EXISTS admins;
