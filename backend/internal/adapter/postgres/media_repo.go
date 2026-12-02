package postgres

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
)

// MediaRepository implements media.Repository backed by PostgreSQL.
type MediaRepository struct {
	db *DB
}

func NewMediaRepository(db *DB) *MediaRepository {
	return &MediaRepository{db: db}
}

func (r *MediaRepository) FindByUserSHA256(ctx context.Context, userID uuid.UUID, sha256 string) (media.Asset, error) {
	return r.scanAsset(r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, sha256, mime_type, filename, size_bytes, bucket, storage_key, COALESCE(thumbnail_key, ''), meta, upload_status, created_at
		FROM media_assets WHERE user_id = $1 AND sha256 = $2
	`, userID, sha256))
}

func (r *MediaRepository) CreateAsset(ctx context.Context, a media.Asset) (media.Asset, error) {
	metaJSON, err := json.Marshal(a.Meta)
	if err != nil {
		return media.Asset{}, err
	}
	out, err := r.scanAsset(r.db.Pool.QueryRow(ctx, `
		INSERT INTO media_assets (id, user_id, sha256, mime_type, filename, size_bytes, bucket, storage_key, thumbnail_key, meta, upload_status, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10::jsonb, $11, $12)
		RETURNING id, user_id, sha256, mime_type, filename, size_bytes, bucket, storage_key, COALESCE(thumbnail_key, ''), meta, upload_status, created_at
	`, a.ID, a.UserID, a.SHA256, a.MimeType, a.Filename, a.SizeBytes, a.Bucket, a.StorageKey, a.ThumbnailKey, metaJSON, a.UploadStatus, a.CreatedAt))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return media.Asset{}, domain.ErrConflict
		}
		return media.Asset{}, err
	}
	return out, nil
}

func (r *MediaRepository) GetAsset(ctx context.Context, userID, assetID uuid.UUID) (media.Asset, error) {
	return r.scanAsset(r.db.Pool.QueryRow(ctx, `
		SELECT id, user_id, sha256, mime_type, filename, size_bytes, bucket, storage_key, COALESCE(thumbnail_key, ''), meta, upload_status, created_at
		FROM media_assets WHERE id = $1 AND user_id = $2
	`, assetID, userID))
}

func (r *MediaRepository) MarkUploaded(ctx context.Context, userID, assetID uuid.UUID, sizeBytes int64, thumbKey string, meta media.AssetMeta) (media.Asset, error) {
	metaJSON, _ := json.Marshal(meta)
	return r.scanAsset(r.db.Pool.QueryRow(ctx, `
		UPDATE media_assets
		SET upload_status = 'uploaded',
		    size_bytes = $3,
		    thumbnail_key = COALESCE(NULLIF($4, ''), thumbnail_key),
		    meta = $5::jsonb
		WHERE id = $1 AND user_id = $2
		RETURNING id, user_id, sha256, mime_type, filename, size_bytes, bucket, storage_key, COALESCE(thumbnail_key, ''), meta, upload_status, created_at
	`, assetID, userID, sizeBytes, thumbKey, metaJSON))
}

func (r *MediaRepository) scanAsset(row rowScanner) (media.Asset, error) {
	var a media.Asset
	var metaRaw []byte
	err := row.Scan(&a.ID, &a.UserID, &a.SHA256, &a.MimeType, &a.Filename, &a.SizeBytes, &a.Bucket, &a.StorageKey, &a.ThumbnailKey, &metaRaw, &a.UploadStatus, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return media.Asset{}, domain.ErrNotFound
	}
	if err != nil {
		return media.Asset{}, err
	}
	_ = json.Unmarshal(metaRaw, &a.Meta)
	return a, nil
}
