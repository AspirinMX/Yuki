-- +goose Up
DROP INDEX IF EXISTS idx_assistant_sandboxes_avc;
ALTER TABLE assistant_sandboxes DROP COLUMN IF EXISTS avc_checked_at;

-- +goose Down
ALTER TABLE assistant_sandboxes ADD COLUMN avc_checked_at TIMESTAMPTZ;
CREATE INDEX idx_assistant_sandboxes_avc ON assistant_sandboxes (avc_checked_at NULLS FIRST, id) WHERE status = 'running';
