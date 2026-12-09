-- +goose Up
-- Raise the default context input ceiling from 272k to 1M tokens.
-- Only rows still carrying the old default are rewritten; custom values are kept.

ALTER TABLE assistants
    ALTER COLUMN model_config SET DEFAULT '{"max_input_tokens":1000000,"max_output_tokens":128000,"compact_ratio":0.8,"reasoning_effort":"medium","soft_step_warn":500,"hard_step_grace":50,"coalesce_ms":800}'::jsonb;

UPDATE assistants
SET model_config = jsonb_set(model_config, '{max_input_tokens}', '1000000'::jsonb, true),
    updated_at = now()
WHERE model_config->>'max_input_tokens' = '272000';

UPDATE assistant_templates
SET default_model_config = jsonb_set(default_model_config, '{max_input_tokens}', '1000000'::jsonb, true),
    updated_at = now()
WHERE default_model_config->>'max_input_tokens' = '272000';

ALTER TABLE provider_models
    ALTER COLUMN max_input_tokens SET DEFAULT 1000000;

UPDATE provider_models
SET max_input_tokens = 1000000,
    updated_at = now()
WHERE model_type = 'chat' AND max_input_tokens = 272000;

-- +goose Down
-- Restore the previous 272k default for rollback.

ALTER TABLE assistants
    ALTER COLUMN model_config SET DEFAULT '{"max_input_tokens":272000,"max_output_tokens":128000,"compact_ratio":0.8,"reasoning_effort":"medium","soft_step_warn":500,"hard_step_grace":50,"coalesce_ms":800}'::jsonb;

UPDATE assistants
SET model_config = jsonb_set(model_config, '{max_input_tokens}', '272000'::jsonb, true),
    updated_at = now()
WHERE model_config->>'max_input_tokens' = '1000000';

UPDATE assistant_templates
SET default_model_config = jsonb_set(default_model_config, '{max_input_tokens}', '272000'::jsonb, true),
    updated_at = now()
WHERE default_model_config->>'max_input_tokens' = '1000000';

ALTER TABLE provider_models
    ALTER COLUMN max_input_tokens SET DEFAULT 272000;

UPDATE provider_models
SET max_input_tokens = 272000,
    updated_at = now()
WHERE model_type = 'chat' AND max_input_tokens = 1000000;
