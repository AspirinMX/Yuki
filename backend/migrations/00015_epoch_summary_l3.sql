-- +goose Up
-- L3 is epoch summary + two-stage context recall. The old document chunk archive is removed.

ALTER TABLE context_items ADD COLUMN search_text TEXT NOT NULL DEFAULT '';

CREATE TABLE context_summaries (
    id               UUID PRIMARY KEY,
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id     UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    epoch            INT NOT NULL,
    from_item_id     BIGINT NOT NULL,
    to_item_id       BIGINT NOT NULL,
    from_seq         BIGINT,
    to_seq           BIGINT,
    time_from        TIMESTAMPTZ NOT NULL,
    time_to          TIMESTAMPTZ NOT NULL,
    status           TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processing', 'ready', 'failed', 'cancelled')),
    attempts         INT NOT NULL DEFAULT 0,
    summary_md       TEXT NOT NULL DEFAULT '',
    summary_text     TEXT NOT NULL DEFAULT '',
    lang             TEXT NOT NULL DEFAULT 'mixed',
    source_tokens    INT NOT NULL DEFAULT 0,
    summary_tokens   INT NOT NULL DEFAULT 0,
    model            TEXT NOT NULL DEFAULT '',
    error_message    TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    started_at       TIMESTAMPTZ,
    finished_at      TIMESTAMPTZ,
    indexed_at       TIMESTAMPTZ,
    UNIQUE (assistant_id, epoch)
);
CREATE INDEX idx_context_summaries_owner ON context_summaries (user_id, assistant_id, epoch DESC);
CREATE INDEX idx_context_summaries_status ON context_summaries (status, updated_at);

CREATE TABLE context_summary_chunks (
    id            UUID PRIMARY KEY,
    summary_id    UUID NOT NULL REFERENCES context_summaries(id) ON DELETE CASCADE,
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id  UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    chunk_index   INT NOT NULL,
    heading_path  TEXT[] NOT NULL DEFAULT '{}',
    content_md    TEXT NOT NULL,
    content_text  TEXT NOT NULL,
    token_count   INT NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (summary_id, chunk_index)
);
CREATE INDEX idx_context_summary_chunks_owner ON context_summary_chunks (user_id, assistant_id, summary_id, chunk_index);

DROP TABLE archive_chunks;
DROP TABLE archive_documents;
ALTER TABLE assistants DROP COLUMN archived_until_seq;
DELETE FROM memory_outbox_events WHERE event_type LIKE 'archive.%';

-- +goose Down
DROP TABLE context_summary_chunks;
DROP TABLE context_summaries;
ALTER TABLE context_items DROP COLUMN search_text;

ALTER TABLE assistants ADD COLUMN archived_until_seq BIGINT NOT NULL DEFAULT 0;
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
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ
);
CREATE INDEX idx_archive_docs_owner ON archive_documents (user_id, assistant_id, source_type, created_at DESC);
CREATE UNIQUE INDEX idx_archive_docs_dedup ON archive_documents (user_id, assistant_id, source_type, checksum)
    WHERE checksum <> '' AND deleted_at IS NULL;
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