-- +goose Up
ALTER TABLE users ADD COLUMN IF NOT EXISTS local_db_key_enc BYTEA;

-- +goose Down
ALTER TABLE users DROP COLUMN IF EXISTS local_db_key_enc;
