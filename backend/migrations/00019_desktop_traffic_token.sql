-- +goose Up
-- +goose StatementBegin
ALTER TABLE desktop_sandboxes
    ADD COLUMN IF NOT EXISTS traffic_token_enc TEXT NOT NULL DEFAULT '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
ALTER TABLE desktop_sandboxes DROP COLUMN IF EXISTS traffic_token_enc;
-- +goose StatementEnd
