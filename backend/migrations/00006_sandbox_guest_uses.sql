-- +goose Up
ALTER TABLE assistant_sandboxes
    ADD COLUMN provider_timeout_sec INT NOT NULL DEFAULT 0,
    ADD COLUMN maintenance_checked_at TIMESTAMPTZ,
    ADD COLUMN avc_checked_at TIMESTAMPTZ;

CREATE TABLE sandbox_guest_uses (
    id                  UUID PRIMARY KEY,
    sandbox_id          UUID NOT NULL REFERENCES assistant_sandboxes(id) ON DELETE CASCADE,
    external_sandbox_id TEXT NOT NULL,
    expires_at          TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_sandbox_guest_uses_instance ON sandbox_guest_uses (sandbox_id, external_sandbox_id, expires_at);
CREATE INDEX idx_sandbox_guest_uses_expiry ON sandbox_guest_uses (expires_at);
CREATE INDEX idx_assistant_sandboxes_avc ON assistant_sandboxes (avc_checked_at NULLS FIRST, id) WHERE status = 'running';

-- +goose Down
DROP TABLE sandbox_guest_uses;
DROP INDEX idx_assistant_sandboxes_avc;
ALTER TABLE assistant_sandboxes
    DROP COLUMN provider_timeout_sec,
    DROP COLUMN maintenance_checked_at,
    DROP COLUMN avc_checked_at;
