-- +goose Up
ALTER TABLE assistants ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE assistant_templates ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE assistant_schedules ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE working_memory_sections ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE episodic_memories ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE archive_documents ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE invite_codes ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE mcp_servers ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE providers ADD COLUMN deleted_at TIMESTAMPTZ;
ALTER TABLE provider_models ADD COLUMN deleted_at TIMESTAMPTZ;

ALTER TABLE working_memory_sections DROP CONSTRAINT working_memory_sections_assistant_id_slug_key;
CREATE UNIQUE INDEX idx_working_sections_active_slug ON working_memory_sections (assistant_id, slug) WHERE deleted_at IS NULL;
ALTER TABLE working_memory_entries DROP CONSTRAINT working_memory_entries_section_id_entry_key_key;
CREATE UNIQUE INDEX idx_working_entries_active_key ON working_memory_entries (section_id, entry_key) WHERE NOT is_deleted;
ALTER TABLE mcp_servers DROP CONSTRAINT mcp_servers_user_id_name_key;
CREATE UNIQUE INDEX idx_mcp_servers_active_name ON mcp_servers (user_id, name) WHERE deleted_at IS NULL;
ALTER TABLE providers DROP CONSTRAINT providers_name_key;
CREATE UNIQUE INDEX idx_providers_active_name ON providers (name) WHERE deleted_at IS NULL;
ALTER TABLE provider_models DROP CONSTRAINT provider_models_provider_id_model_id_key;
CREATE UNIQUE INDEX idx_provider_models_active_name ON provider_models (provider_id, model_id) WHERE deleted_at IS NULL;

DROP INDEX idx_providers_single_default_per_category;
CREATE UNIQUE INDEX idx_providers_single_default_per_category ON providers (category) WHERE is_default AND deleted_at IS NULL;
DROP INDEX idx_provider_models_single_default_per_type;
CREATE UNIQUE INDEX idx_provider_models_single_default_per_type ON provider_models (model_type) WHERE is_default AND deleted_at IS NULL;
DROP INDEX idx_archive_docs_dedup;
CREATE UNIQUE INDEX idx_archive_docs_dedup ON archive_documents (user_id, assistant_id, source_type, checksum)
    WHERE checksum <> '' AND deleted_at IS NULL;

CREATE TABLE resource_deactivations (
    kind        TEXT NOT NULL CHECK (kind IN ('assistant', 'schedule')),
    resource_id UUID NOT NULL,
    user_id     UUID NOT NULL REFERENCES users(id),
    external_id TEXT NOT NULL DEFAULT '',
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at    TIMESTAMPTZ,
    PRIMARY KEY (kind, resource_id)
);
CREATE INDEX idx_pending_resource_deactivations ON resource_deactivations (next_attempt_at, resource_id) WHERE completed_at IS NULL;

ALTER TABLE assistant_sandboxes ADD COLUMN retired_at TIMESTAMPTZ;
ALTER TABLE assistant_sandboxes DROP CONSTRAINT assistant_sandboxes_user_id_assistant_id_key;
CREATE UNIQUE INDEX idx_assistant_sandboxes_current ON assistant_sandboxes (user_id, assistant_id) WHERE retired_at IS NULL;

-- +goose Down
-- An older binary reads every row. Reject rollback once it would expose deleted content.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM assistants WHERE deleted_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM assistant_templates WHERE deleted_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM assistant_schedules WHERE deleted_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM working_memory_sections WHERE deleted_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM episodic_memories WHERE deleted_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM archive_documents WHERE deleted_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM invite_codes WHERE deleted_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM mcp_servers WHERE deleted_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM providers WHERE deleted_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM provider_models WHERE deleted_at IS NOT NULL)
        OR EXISTS (SELECT 1 FROM assistant_sandboxes WHERE retired_at IS NOT NULL)
        OR EXISTS (
            SELECT 1 FROM working_memory_entries GROUP BY section_id, entry_key HAVING count(*) > 1
        )
    THEN
        RAISE EXCEPTION 'rollback would expose soft-deleted resources';
    END IF;
END $$;
-- +goose StatementEnd
DROP INDEX idx_assistant_sandboxes_current;
ALTER TABLE assistant_sandboxes DROP COLUMN retired_at, ADD UNIQUE (user_id, assistant_id);
DROP TABLE resource_deactivations;

DROP INDEX idx_archive_docs_dedup;
CREATE UNIQUE INDEX idx_archive_docs_dedup ON archive_documents (user_id, assistant_id, source_type, checksum) WHERE checksum <> '';
DROP INDEX idx_provider_models_single_default_per_type;
CREATE UNIQUE INDEX idx_provider_models_single_default_per_type ON provider_models (model_type) WHERE is_default;
DROP INDEX idx_providers_single_default_per_category;
CREATE UNIQUE INDEX idx_providers_single_default_per_category ON providers (category) WHERE is_default;
DROP INDEX idx_provider_models_active_name;
ALTER TABLE provider_models DROP COLUMN deleted_at, ADD UNIQUE (provider_id, model_id);
DROP INDEX idx_providers_active_name;
ALTER TABLE providers DROP COLUMN deleted_at, ADD UNIQUE (name);
DROP INDEX idx_mcp_servers_active_name;
ALTER TABLE mcp_servers DROP COLUMN deleted_at, ADD UNIQUE (user_id, name);
DROP INDEX idx_working_entries_active_key;
ALTER TABLE working_memory_entries ADD UNIQUE (section_id, entry_key);
DROP INDEX idx_working_sections_active_slug;
ALTER TABLE working_memory_sections DROP COLUMN deleted_at, ADD UNIQUE (assistant_id, slug);
ALTER TABLE invite_codes DROP COLUMN deleted_at;
ALTER TABLE archive_documents DROP COLUMN deleted_at;
ALTER TABLE episodic_memories DROP COLUMN deleted_at;
ALTER TABLE assistant_schedules DROP COLUMN deleted_at;
ALTER TABLE assistant_templates DROP COLUMN deleted_at;
ALTER TABLE assistants DROP COLUMN deleted_at;
