-- +goose Up
-- +goose StatementBegin
-- CubeSandbox and the guest-agent data plane are gone. Desktop instances live
-- in desktop_sandboxes and their usage is recorded in sandbox_usage_segments.
DROP TABLE IF EXISTS sandbox_guest_uses;
DROP TABLE IF EXISTS assistant_sandboxes;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE TABLE IF NOT EXISTS assistant_sandboxes (
    id                  UUID PRIMARY KEY,
    user_id             UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id        UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    provider            TEXT NOT NULL DEFAULT 'cubesandbox',
    external_sandbox_id TEXT NOT NULL DEFAULT '',
    snapshot_id         TEXT NOT NULL DEFAULT '',
    template_id         TEXT NOT NULL DEFAULT '',
    status              TEXT NOT NULL DEFAULT 'cold',
    auth_token_enc      TEXT NOT NULL DEFAULT '',
    idle_timeout_sec    INT NOT NULL DEFAULT 900,
    last_active_at      TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, assistant_id)
);
CREATE TABLE IF NOT EXISTS sandbox_guest_uses (
    id                 UUID PRIMARY KEY,
    sandbox_id         UUID NOT NULL REFERENCES assistant_sandboxes(id) ON DELETE CASCADE,
    external_sandbox_id TEXT NOT NULL,
    expires_at         TIMESTAMPTZ NOT NULL
);
-- +goose StatementEnd
