-- +goose Up
-- +goose StatementBegin

-- 1. Track timeline archival watermark on assistants (L3 archive_chunks)
ALTER TABLE assistants
    ADD COLUMN IF NOT EXISTS archived_until_seq BIGINT NOT NULL DEFAULT 0;

-- 2. Streamlined L2 Episodic Memories (authoritative store in PG; search indexed in Elasticsearch via Outbox CDC)
CREATE TABLE episodic_memories (
    id               UUID PRIMARY KEY,
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id     UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    scope            TEXT NOT NULL DEFAULT 'assistant' CHECK (scope IN ('assistant', 'global_personal')),
    content          TEXT NOT NULL,
    tags             TEXT[] NOT NULL DEFAULT '{}',
    event_at         TIMESTAMPTZ,
    valid_from       TIMESTAMPTZ NOT NULL DEFAULT now(),
    valid_to         TIMESTAMPTZ,
    superseded_by    UUID REFERENCES episodic_memories(id) ON DELETE SET NULL,
    source_run_id    UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    source_seq_start BIGINT,
    source_seq_end   BIGINT,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_episodic_user_active ON episodic_memories (user_id, assistant_id, scope, created_at DESC) WHERE valid_to IS NULL;
CREATE INDEX idx_episodic_user_reindex ON episodic_memories (user_id, created_at ASC);

-- 3. L3 Archive Documents & Chunks (authoritative raw text in PG; zero heavy vector/GIN indexes on PG primary)
CREATE TABLE archive_documents (
    id            UUID PRIMARY KEY,
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id  UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    scope         TEXT NOT NULL DEFAULT 'assistant' CHECK (scope IN ('assistant', 'user_vault')),
    source_type   TEXT NOT NULL CHECK (source_type IN ('timeline_segment', 'uploaded_file', 'visual_document', 'web_snapshot', 'note')),
    asset_id      UUID REFERENCES media_assets(id) ON DELETE SET NULL,
    title         TEXT NOT NULL DEFAULT '',
    source_url    TEXT NOT NULL DEFAULT '',
    seq_start     BIGINT,
    seq_end       BIGINT,
    checksum      TEXT NOT NULL DEFAULT '',
    chunk_count   INT NOT NULL DEFAULT 0,
    ingest_status TEXT NOT NULL DEFAULT 'ready' CHECK (ingest_status IN ('pending', 'processing', 'ready', 'failed')),
    error_message TEXT NOT NULL DEFAULT '',
    metadata      JSONB NOT NULL DEFAULT '{}',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_archive_docs_owner ON archive_documents (user_id, assistant_id, source_type, created_at DESC);
CREATE UNIQUE INDEX idx_archive_docs_dedup ON archive_documents (user_id, assistant_id, source_type, checksum) WHERE checksum <> '';

CREATE TABLE archive_chunks (
    id           UUID PRIMARY KEY,
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    doc_id       UUID NOT NULL REFERENCES archive_documents(id) ON DELETE CASCADE,
    assistant_id UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    scope        TEXT NOT NULL DEFAULT 'assistant' CHECK (scope IN ('assistant', 'user_vault')),
    chunk_index  INT NOT NULL,
    content      TEXT NOT NULL,
    token_count  INT NOT NULL DEFAULT 0,
    metadata     JSONB NOT NULL DEFAULT '{}',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (doc_id, chunk_index)
);
CREATE INDEX idx_archive_chunks_user_doc ON archive_chunks (user_id, doc_id, chunk_index);
CREATE INDEX idx_archive_chunks_user_reindex ON archive_chunks (user_id, created_at ASC);

-- 4. Transactional Outbox table watched exclusively by Debezium PG Connector (Outbox EventRouter)
CREATE TABLE memory_outbox_events (
    id             UUID PRIMARY KEY,
    user_id        UUID NOT NULL,
    routing_key    TEXT NOT NULL,
    topic_suffix   TEXT NOT NULL DEFAULT 'index.v1',
    event_type     TEXT NOT NULL,
    aggregate_type TEXT NOT NULL,
    aggregate_id   UUID NOT NULL,
    payload        JSONB NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_memory_outbox_created ON memory_outbox_events (created_at);

-- 5. Per-Assistant Cloud Sandbox Lifecycle Metadata (CubeSandbox KVM / PagetableVM)
CREATE TABLE assistant_sandboxes (
    id                  UUID PRIMARY KEY,
    user_id             UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id        UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    provider            TEXT NOT NULL DEFAULT 'cubesandbox',
    external_sandbox_id TEXT NOT NULL DEFAULT '',
    snapshot_id         TEXT NOT NULL DEFAULT '',
    template_id         TEXT NOT NULL DEFAULT '',
    status              TEXT NOT NULL DEFAULT 'cold' CHECK (status IN ('cold', 'running', 'paused')),
    auth_token_enc      TEXT NOT NULL DEFAULT '',
    idle_timeout_sec    INT NOT NULL DEFAULT 900 CHECK (idle_timeout_sec > 0),
    last_active_at      TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, assistant_id)
);
CREATE INDEX idx_assistant_sandboxes_idle ON assistant_sandboxes (status, last_active_at);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS assistant_sandboxes;
DROP TABLE IF EXISTS memory_outbox_events;
DROP TABLE IF EXISTS archive_chunks;
DROP TABLE IF EXISTS archive_documents;
DROP TABLE IF EXISTS episodic_memories;
ALTER TABLE assistants DROP COLUMN IF EXISTS archived_until_seq;
-- +goose StatementEnd
