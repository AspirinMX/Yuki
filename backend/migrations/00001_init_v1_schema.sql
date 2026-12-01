-- +goose Up
-- +goose StatementBegin

-- 1. Accounts, Invite Codes & Multi-Device Sessions
CREATE TABLE users (
    id              UUID PRIMARY KEY,
    email           TEXT NOT NULL UNIQUE,
    username        TEXT NOT NULL UNIQUE,
    password_hash   TEXT NOT NULL,
    display_name    TEXT NOT NULL DEFAULT '',
    avatar_asset_id UUID,
    role            TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin')),
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    invited_by_code TEXT,
    settings        JSONB NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE invite_codes (
    id          UUID PRIMARY KEY,
    code        TEXT NOT NULL UNIQUE,
    created_by  UUID REFERENCES users(id) ON DELETE SET NULL,
    note        TEXT NOT NULL DEFAULT '',
    max_uses    INT CHECK (max_uses IS NULL OR max_uses > 0),
    used_count  INT NOT NULL DEFAULT 0 CHECK (used_count >= 0),
    disabled    BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE invite_redemptions (
    id             BIGSERIAL PRIMARY KEY,
    invite_code_id UUID NOT NULL REFERENCES invite_codes(id) ON DELETE CASCADE,
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    redeemed_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (invite_code_id, user_id)
);

CREATE TABLE user_sessions (
    id                 UUID PRIMARY KEY,
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    device_id          TEXT NOT NULL,
    device_name        TEXT NOT NULL DEFAULT '',
    platform           TEXT NOT NULL CHECK (platform IN ('ios', 'android', 'web', 'admin_web')),
    push_token         TEXT,
    refresh_token_hash TEXT NOT NULL UNIQUE,
    expires_at         TIMESTAMPTZ NOT NULL,
    revoked_at         TIMESTAMPTZ,
    last_seen_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_user_sessions_user ON user_sessions (user_id) WHERE revoked_at IS NULL;
CREATE INDEX idx_user_sessions_device ON user_sessions (user_id, device_id);

-- 2. Assistants, Templates & User-Visible Telegram Timeline
CREATE TABLE assistant_templates (
    id                   UUID PRIMARY KEY,
    name                 TEXT NOT NULL,
    avatar_url           TEXT NOT NULL DEFAULT '',
    bio                  TEXT NOT NULL DEFAULT '',
    system_prompt        TEXT NOT NULL,
    default_model_name   TEXT NOT NULL DEFAULT 'gpt-6.2-astra',
    default_model_config JSONB NOT NULL DEFAULT '{}',
    default_tool_config  JSONB NOT NULL DEFAULT '{}',
    sort_order           INT NOT NULL DEFAULT 0,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE assistants (
    id                 UUID PRIMARY KEY,
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name               TEXT NOT NULL,
    avatar_asset_id    UUID,
    bio                TEXT NOT NULL DEFAULT '',
    system_prompt      TEXT NOT NULL,
    model_name         TEXT NOT NULL DEFAULT 'gpt-6.2-astra',
    model_config       JSONB NOT NULL DEFAULT '{"max_input_tokens":272000,"max_output_tokens":128000,"compact_ratio":0.8,"reasoning_effort":"medium","soft_step_warn":500,"hard_step_grace":50,"coalesce_ms":800}',
    tool_config        JSONB NOT NULL DEFAULT '{"tavily_enabled":true,"mcp_ids":[],"review_policy":"default"}',
    last_seq           BIGINT NOT NULL DEFAULT 0,
    last_read_seq      BIGINT NOT NULL DEFAULT 0,
    current_epoch      INT NOT NULL DEFAULT 1,
    working_memory_rev BIGINT NOT NULL DEFAULT 0,
    pinned             BOOLEAN NOT NULL DEFAULT FALSE,
    archived           BOOLEAN NOT NULL DEFAULT FALSE,
    last_message_at    TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_assistants_user_order ON assistants (user_id, pinned DESC, last_message_at DESC NULLS LAST);

CREATE TABLE messages (
    id            UUID PRIMARY KEY,
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id  UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    seq           BIGINT NOT NULL,
    client_msg_id TEXT,
    role          TEXT NOT NULL CHECK (role IN ('user', 'assistant', 'system_event')),
    sender_type   TEXT NOT NULL CHECK (sender_type IN ('user', 'send_message_tool', 'system')),
    run_id        UUID,
    tool_call_id  UUID,
    content_text  TEXT NOT NULL DEFAULT '',
    parts         JSONB NOT NULL DEFAULT '[]',
    reply_to_seq  BIGINT,
    metadata      JSONB NOT NULL DEFAULT '{}',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (assistant_id, seq),
    UNIQUE (assistant_id, client_msg_id)
);
CREATE INDEX idx_messages_timeline ON messages (user_id, assistant_id, seq DESC);

-- 3. Agent Runs, System Reminders & Tool Calls (First-Class Persistence)
CREATE TABLE agent_runs (
    id                 UUID PRIMARY KEY,
    user_id            UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id       UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    workflow_id        TEXT NOT NULL,
    trigger_type       TEXT NOT NULL CHECK (trigger_type IN ('user_message', 'schedule')),
    status             TEXT NOT NULL CHECK (status IN ('running', 'completed', 'force_stopped', 'failed', 'cancelled')),
    total_steps        INT NOT NULL DEFAULT 0,
    soft_warned_at     INT,
    last_input_tokens  INT NOT NULL DEFAULT 0,
    last_cached_tokens INT NOT NULL DEFAULT 0,
    last_output_tokens INT NOT NULL DEFAULT 0,
    error_info         JSONB,
    started_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at        TIMESTAMPTZ
);
CREATE INDEX idx_agent_runs_assistant ON agent_runs (user_id, assistant_id, started_at DESC);
CREATE INDEX idx_agent_runs_status ON agent_runs (status, started_at DESC);

CREATE TABLE system_reminders (
    id               UUID PRIMARY KEY,
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id     UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    run_id           UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    epoch            INT NOT NULL,
    step_no          INT NOT NULL,
    trigger_kinds    TEXT[] NOT NULL DEFAULT '{}',
    working_rev_from BIGINT,
    working_rev_to   BIGINT,
    schedule_ids     UUID[] NOT NULL DEFAULT '{}',
    user_msg_seqs    BIGINT[] NOT NULL DEFAULT '{}',
    rendered_content TEXT NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_system_reminders_run ON system_reminders (assistant_id, run_id, step_no);

CREATE TABLE tool_calls (
    id               UUID PRIMARY KEY,
    user_id          UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id     UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    run_id           UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    epoch            INT NOT NULL,
    step_no          INT NOT NULL,
    provider_call_id TEXT NOT NULL,
    tool_name        TEXT NOT NULL,
    arguments        JSONB NOT NULL DEFAULT '{}',
    status           TEXT NOT NULL CHECK (status IN ('running', 'succeeded', 'failed', 'blocked_by_reviewer')),
    review_decision  TEXT NOT NULL DEFAULT 'skipped' CHECK (review_decision IN ('skipped', 'allow', 'deny')),
    review_reason    TEXT NOT NULL DEFAULT '',
    output_content   TEXT NOT NULL DEFAULT '',
    sent_message_id  UUID REFERENCES messages(id) ON DELETE SET NULL,
    duration_ms      INT NOT NULL DEFAULT 0,
    started_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at      TIMESTAMPTZ
);
CREATE INDEX idx_tool_calls_run ON tool_calls (assistant_id, run_id, step_no);
CREATE INDEX idx_tool_calls_review ON tool_calls (user_id, review_decision, started_at DESC) WHERE review_decision <> 'skipped';

-- 4. Model Context Items & Self-Sent Compact Checkpoints
CREATE TABLE context_items (
    id                   BIGSERIAL PRIMARY KEY,
    user_id              UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id         UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    run_id               UUID REFERENCES agent_runs(id) ON DELETE SET NULL,
    epoch                INT NOT NULL,
    step_no              INT NOT NULL DEFAULT 0,
    item_type            TEXT NOT NULL CHECK (item_type IN ('user_message', 'system_reminder', 'reasoning', 'assistant_message', 'function_call', 'function_call_output')),
    model_name           TEXT NOT NULL DEFAULT '',
    ref_message_id       UUID REFERENCES messages(id) ON DELETE SET NULL,
    ref_reminder_id      UUID REFERENCES system_reminders(id) ON DELETE SET NULL,
    ref_tool_call_id     UUID REFERENCES tool_calls(id) ON DELETE SET NULL,
    payload              JSONB NOT NULL,
    working_rev_injected BIGINT,
    token_count          INT NOT NULL DEFAULT 0,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_context_items_epoch ON context_items (assistant_id, epoch, id);

CREATE TABLE context_checkpoints (
    id                        BIGSERIAL PRIMARY KEY,
    user_id                   UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id              UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    epoch                     INT NOT NULL,
    summary_text              TEXT NOT NULL,
    working_baseline_snapshot TEXT NOT NULL DEFAULT '',
    baseline_working_rev      BIGINT NOT NULL DEFAULT 0,
    covers_until_item_id      BIGINT NOT NULL DEFAULT 0,
    covers_until_seq          BIGINT NOT NULL DEFAULT 0,
    token_count               INT NOT NULL DEFAULT 0,
    created_at                TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (assistant_id, epoch)
);

-- 5. Working Memory (Sections + Entries + Revision Changelog)
CREATE TABLE working_memory_sections (
    id           UUID PRIMARY KEY,
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    slug         TEXT NOT NULL,
    title        TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    sort_order   INT NOT NULL DEFAULT 0,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (assistant_id, slug)
);

CREATE TABLE working_memory_entries (
    id           UUID PRIMARY KEY,
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    section_id   UUID NOT NULL REFERENCES working_memory_sections(id) ON DELETE CASCADE,
    entry_key    TEXT NOT NULL,
    content      TEXT NOT NULL,
    current_rev  BIGINT NOT NULL,
    is_deleted   BOOLEAN NOT NULL DEFAULT FALSE,
    updated_by   TEXT NOT NULL CHECK (updated_by IN ('main_agent', 'memory_curator', 'user')),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (section_id, entry_key)
);
CREATE INDEX idx_working_entries_active ON working_memory_entries (assistant_id, section_id) WHERE NOT is_deleted;

CREATE TABLE working_memory_changelog (
    assistant_id  UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    rev           BIGINT NOT NULL,
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    section_slug  TEXT NOT NULL,
    section_title TEXT NOT NULL,
    entry_id      UUID,
    entry_key     TEXT NOT NULL DEFAULT '',
    op            TEXT NOT NULL CHECK (op IN ('SECTION_CREATED', 'SECTION_UPDATED', 'SECTION_DELETED', 'ENTRY_ADDED', 'ENTRY_UPDATED', 'ENTRY_DELETED')),
    new_content   TEXT NOT NULL DEFAULT '',
    origin_run_id UUID,
    origin_step   INT,
    updated_by    TEXT NOT NULL CHECK (updated_by IN ('main_agent', 'memory_curator', 'user')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (assistant_id, rev)
);

-- 6. RustFS Media Assets (Base64 hydrated on demand; no external URLs sent to OpenAI)
CREATE TABLE media_assets (
    id            UUID PRIMARY KEY,
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    sha256        TEXT NOT NULL,
    mime_type     TEXT NOT NULL,
    filename      TEXT NOT NULL,
    size_bytes    BIGINT NOT NULL,
    bucket        TEXT NOT NULL,
    storage_key   TEXT NOT NULL,
    thumbnail_key TEXT,
    meta          JSONB NOT NULL DEFAULT '{}',
    upload_status TEXT NOT NULL DEFAULT 'pending' CHECK (upload_status IN ('pending', 'uploaded', 'failed')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, sha256)
);
CREATE INDEX idx_media_assets_user ON media_assets (user_id, created_at DESC);

-- 7. Assistant Schedules, MCP Servers & System Settings
CREATE TABLE assistant_schedules (
    id                   UUID PRIMARY KEY,
    user_id              UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assistant_id         UUID NOT NULL REFERENCES assistants(id) ON DELETE CASCADE,
    temporal_schedule_id TEXT NOT NULL UNIQUE,
    name                 TEXT NOT NULL,
    schedule_type        TEXT NOT NULL CHECK (schedule_type IN ('cron', 'once')),
    cron_expr            TEXT,
    run_at               TIMESTAMPTZ,
    timezone             TEXT NOT NULL DEFAULT 'Asia/Shanghai',
    prompt_payload       TEXT NOT NULL,
    enabled              BOOLEAN NOT NULL DEFAULT TRUE,
    last_triggered_at    TIMESTAMPTZ,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_schedules_assistant ON assistant_schedules (user_id, assistant_id);

CREATE TABLE mcp_servers (
    id              UUID PRIMARY KEY,
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name            TEXT NOT NULL,
    transport       TEXT NOT NULL CHECK (transport IN ('http', 'stdio')),
    endpoint_or_cmd TEXT NOT NULL,
    args            JSONB NOT NULL DEFAULT '[]',
    headers_enc     BYTEA,
    enabled         BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, name)
);

CREATE TABLE system_settings (
    key        TEXT PRIMARY KEY,
    value      JSONB NOT NULL,
    updated_by UUID REFERENCES users(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS system_settings;
DROP TABLE IF EXISTS mcp_servers;
DROP TABLE IF EXISTS assistant_schedules;
DROP TABLE IF EXISTS media_assets;
DROP TABLE IF EXISTS working_memory_changelog;
DROP TABLE IF EXISTS working_memory_entries;
DROP TABLE IF EXISTS working_memory_sections;
DROP TABLE IF EXISTS context_checkpoints;
DROP TABLE IF EXISTS context_items;
DROP TABLE IF EXISTS tool_calls;
DROP TABLE IF EXISTS system_reminders;
DROP TABLE IF EXISTS agent_runs;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS assistants;
DROP TABLE IF EXISTS assistant_templates;
DROP TABLE IF EXISTS user_sessions;
DROP TABLE IF EXISTS invite_redemptions;
DROP TABLE IF EXISTS invite_codes;
DROP TABLE IF EXISTS users;
-- +goose StatementEnd
