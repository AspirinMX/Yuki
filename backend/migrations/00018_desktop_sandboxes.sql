-- +goose Up
-- +goose StatementBegin

-- E2B desktop instances are per-assistant. The external ID is the E2B sandbox
-- ID; envd and VNC secrets are only stored encrypted.
CREATE TABLE desktop_sandboxes (
    id                 UUID PRIMARY KEY,
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id       UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    external_id        TEXT NOT NULL DEFAULT '',
    envd_token_enc     TEXT NOT NULL DEFAULT '',
    vnc_password_enc   TEXT NOT NULL DEFAULT '',
    template_id        TEXT NOT NULL DEFAULT 'yuki-desktop-v1',
    status             TEXT NOT NULL DEFAULT 'cold'
                       CHECK (status IN ('cold', 'creating', 'initializing', 'running',
                                         'pausing', 'paused', 'resuming', 'destroying',
                                         'destroyed', 'failed')),
    error_message      TEXT NOT NULL DEFAULT '',
    last_started_at    TIMESTAMPTZ,
    paused_at          TIMESTAMPTZ,
    last_backup_at     TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, assistant_id)
);
CREATE INDEX idx_desktop_sandboxes_status ON desktop_sandboxes (status, updated_at DESC);

CREATE TABLE desktop_viewer_tickets (
    id          UUID PRIMARY KEY,
    sandbox_id  UUID NOT NULL REFERENCES desktop_sandboxes(id) ON DELETE CASCADE,
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash  TEXT NOT NULL UNIQUE,
    expires_at  TIMESTAMPTZ NOT NULL,
    revoked_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_desktop_viewer_tickets_sandbox ON desktop_viewer_tickets (sandbox_id, expires_at);

-- Per-user data encryption key. The DEK is random; only the master-key-wrapped
-- copy and its nonce are persisted.
CREATE TABLE desktop_data_keys (
    user_id      UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    key_version  INT NOT NULL DEFAULT 1,
    wrapped_dek  BYTEA NOT NULL,
    nonce        BYTEA NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    rotated_at   TIMESTAMPTZ
);

CREATE TABLE desktop_backups (
    id                 UUID PRIMARY KEY,
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    sandbox_id         UUID NOT NULL REFERENCES desktop_sandboxes(id) ON DELETE CASCADE,
    kind               TEXT NOT NULL CHECK (kind IN ('pause', 'destroy')),
    restic_snapshot_id TEXT NOT NULL DEFAULT '',
    key_version        INT NOT NULL,
    size_bytes         BIGINT NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    verified_at        TIMESTAMPTZ
);
CREATE INDEX idx_desktop_backups_sandbox ON desktop_backups (sandbox_id, created_at DESC);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS desktop_backups;
DROP TABLE IF EXISTS desktop_data_keys;
DROP TABLE IF EXISTS desktop_viewer_tickets;
DROP TABLE IF EXISTS desktop_sandboxes;
-- +goose StatementEnd
