-- +goose Up
-- +goose StatementBegin

CREATE TABLE assistant_webhooks (
    id                UUID PRIMARY KEY,
    user_id           UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id      UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    name              TEXT NOT NULL,
    description       TEXT NOT NULL DEFAULT '',
    token_hash        TEXT NOT NULL UNIQUE,
    token_ciphertext  BYTEA NOT NULL,
    token_prefix      TEXT NOT NULL DEFAULT '',
    enabled           BOOLEAN NOT NULL DEFAULT TRUE,
    disabled_by_admin BOOLEAN NOT NULL DEFAULT FALSE,
    trigger_count     BIGINT NOT NULL DEFAULT 0 CHECK (trigger_count >= 0),
    last_triggered_at TIMESTAMPTZ,
    last_status       TEXT NOT NULL DEFAULT '',
    last_error        TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at        TIMESTAMPTZ
);

CREATE INDEX idx_assistant_webhooks_owner
    ON assistant_webhooks (user_id, assistant_id, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX idx_assistant_webhooks_admin_list
    ON assistant_webhooks (created_at DESC)
    WHERE deleted_at IS NULL;

ALTER TABLE agent_runs DROP CONSTRAINT IF EXISTS agent_runs_trigger_type_check;
ALTER TABLE agent_runs ADD CONSTRAINT agent_runs_trigger_type_check
    CHECK (trigger_type IN ('user_message', 'schedule', 'webhook'));

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM agent_runs WHERE trigger_type = 'webhook') THEN
        RAISE EXCEPTION 'cannot rollback: agent_runs contains webhook-triggered runs';
    END IF;
END $$;

ALTER TABLE agent_runs DROP CONSTRAINT IF EXISTS agent_runs_trigger_type_check;
ALTER TABLE agent_runs ADD CONSTRAINT agent_runs_trigger_type_check
    CHECK (trigger_type IN ('user_message', 'schedule'));

DROP TABLE IF EXISTS assistant_webhooks;

-- +goose StatementEnd
