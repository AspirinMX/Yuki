-- +goose Up
ALTER TABLE media_assets
    ADD COLUMN multipart_id TEXT,
    ADD COLUMN upload_expires_at TIMESTAMPTZ;

CREATE INDEX idx_media_assets_expired_upload
    ON media_assets (upload_expires_at)
    WHERE upload_status = 'pending' AND multipart_id IS NOT NULL;

-- +goose Down
DROP INDEX idx_media_assets_expired_upload;
ALTER TABLE media_assets DROP COLUMN upload_expires_at, DROP COLUMN multipart_id;
