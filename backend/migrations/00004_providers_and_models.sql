-- +goose Up
-- +goose StatementBegin

-- 1. Dynamic upstream providers (LLM & Web Search / Tavily) managed via Admin Console
--    instead of static environment variables. API keys are encrypted at rest with AES-256-GCM.
CREATE TABLE providers (
    id           UUID PRIMARY KEY,
    name         TEXT NOT NULL UNIQUE,
    category     TEXT NOT NULL CHECK (category IN ('llm', 'search')),
    driver       TEXT NOT NULL CHECK (driver IN ('openai_responses', 'tavily')),
    base_url     TEXT NOT NULL,
    api_key_enc  BYTEA,
    api_key_hint TEXT NOT NULL DEFAULT '',
    extra_config JSONB NOT NULL DEFAULT '{}'::jsonb,
    is_default   BOOLEAN NOT NULL DEFAULT FALSE,
    enabled      BOOLEAN NOT NULL DEFAULT TRUE,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_providers_category_enabled ON providers (category, enabled);
CREATE UNIQUE INDEX idx_providers_single_default_per_category
    ON providers (category)
    WHERE is_default = TRUE;

-- 2. Model catalog bound to LLM providers (both chat models and embedding models).
CREATE TABLE provider_models (
    id                       UUID PRIMARY KEY,
    provider_id              UUID NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
    model_id                 TEXT NOT NULL,
    display_name             TEXT NOT NULL,
    model_type               TEXT NOT NULL CHECK (model_type IN ('chat', 'embedding')),
    max_input_tokens         INT NOT NULL DEFAULT 272000 CHECK (max_input_tokens >= 0),
    max_output_tokens        INT NOT NULL DEFAULT 128000 CHECK (max_output_tokens >= 0),
    embedding_dimensions     INT NOT NULL DEFAULT 0 CHECK (embedding_dimensions >= 0),
    supports_reasoning       BOOLEAN NOT NULL DEFAULT TRUE,
    supports_vision          BOOLEAN NOT NULL DEFAULT TRUE,
    default_reasoning_effort TEXT NOT NULL DEFAULT 'medium'
                             CHECK (default_reasoning_effort IN ('none', 'low', 'medium', 'high', 'xhigh', 'max')),
    is_default               BOOLEAN NOT NULL DEFAULT FALSE,
    enabled                  BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order               INT NOT NULL DEFAULT 0,
    created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (provider_id, model_id)
);

CREATE INDEX idx_provider_models_provider ON provider_models (provider_id, sort_order, model_id);
CREATE INDEX idx_provider_models_type_enabled ON provider_models (model_type, enabled, sort_order);
CREATE UNIQUE INDEX idx_provider_models_single_default_per_type
    ON provider_models (model_type)
    WHERE is_default = TRUE;

-- Seed default OpenAI (LLM) and Tavily (Search) providers with empty API keys ready for Admin setup.
INSERT INTO providers (id, name, category, driver, base_url, api_key_enc, api_key_hint, extra_config, is_default, enabled)
VALUES
    (
        '01950000-0000-7000-8000-000000000001',
        'OpenAI',
        'llm',
        'openai_responses',
        'https://api.openai.com/v1',
        NULL,
        '',
        '{"timeout_seconds": 600}'::jsonb,
        TRUE,
        TRUE
    ),
    (
        '01950000-0000-7000-8000-000000000002',
        'Tavily',
        'search',
        'tavily',
        'https://api.tavily.com',
        NULL,
        '',
        '{"cache_ttl_seconds": 600, "timeout_seconds": 30}'::jsonb,
        TRUE,
        TRUE
    )
ON CONFLICT DO NOTHING;

-- Seed baseline default chat model (gpt-6.2-astra: 272k input / 128k output) and embedding model (512d).
INSERT INTO provider_models (
    id, provider_id, model_id, display_name, model_type,
    max_input_tokens, max_output_tokens, embedding_dimensions,
    supports_reasoning, supports_vision, default_reasoning_effort,
    is_default, enabled, sort_order
)
VALUES
    (
        '01950000-0000-7000-8000-000000000101',
        '01950000-0000-7000-8000-000000000001',
        'gpt-6.2-astra',
        'GPT-6.2 Astra',
        'chat',
        272000,
        128000,
        0,
        TRUE,
        TRUE,
        'medium',
        TRUE,
        TRUE,
        10
    ),
    (
        '01950000-0000-7000-8000-000000000102',
        '01950000-0000-7000-8000-000000000001',
        'text-embedding-3-small',
        'Text Embedding 3 Small',
        'embedding',
        8191,
        0,
        512,
        FALSE,
        FALSE,
        'none',
        TRUE,
        TRUE,
        20
    )
ON CONFLICT DO NOTHING;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS provider_models;
DROP TABLE IF EXISTS providers;
-- +goose StatementEnd
