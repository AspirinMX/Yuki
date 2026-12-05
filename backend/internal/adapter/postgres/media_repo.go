package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
)

// MediaRepository implements media.Repository backed by PostgreSQL.
type MediaRepository struct {
	db *DB
	q  interface {
		QueryRow(context.Context, string, ...any) pgx.Row
	}
}

func NewMediaRepository(db *DB) *MediaRepository {
	return &MediaRepository{db: db, q: db.Pool}
}

const assetColumns = "id, user_id, sha256, mime_type, filename, size_bytes, bucket, storage_key, " +
	"COALESCE(thumbnail_key, ''), meta, upload_status, created_at, COALESCE(multipart_id, ''), upload_expires_at"

func (r *MediaRepository) CreateAsset(ctx context.Context, a media.Asset) (media.Asset, error) {
	metaJSON, err := json.Marshal(a.Meta)
	if err != nil {
		return media.Asset{}, err
	}
	out, err := r.scanAsset(r.q.QueryRow(ctx, `
		INSERT INTO media_assets (id, user_id, sha256, mime_type, filename, size_bytes, bucket, storage_key, thumbnail_key, meta, upload_status, created_at, multipart_id, upload_expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10::jsonb, $11, $12, NULLIF($13, ''), $14)
		RETURNING `+assetColumns, a.ID, a.UserID, a.SHA256, a.MimeType, a.Filename, a.SizeBytes, a.Bucket, a.StorageKey, a.ThumbnailKey, metaJSON, a.UploadStatus, a.CreatedAt, a.MultipartID, a.UploadExpiresAt))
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
	return r.scanAsset(r.q.QueryRow(ctx, `
		SELECT `+assetColumns+`
		FROM media_assets WHERE id = $1 AND user_id = $2
	`, assetID, userID))
}

func (r *MediaRepository) MarkUploaded(ctx context.Context, userID, assetID uuid.UUID, sizeBytes int64, thumbKey string, meta media.AssetMeta) (media.Asset, error) {
	metaJSON, _ := json.Marshal(meta)
	return r.scanAsset(r.q.QueryRow(ctx, `
		UPDATE media_assets
		SET upload_status = 'uploaded', multipart_id = NULL, upload_expires_at = NULL,
		    size_bytes = $3,
		    thumbnail_key = COALESCE(NULLIF($4, ''), thumbnail_key),
		    meta = $5::jsonb
		WHERE id = $1 AND user_id = $2
		RETURNING `+assetColumns, assetID, userID, sizeBytes, thumbKey, metaJSON))
}

func (r *MediaRepository) WithAssetLock(ctx context.Context, userID, assetID uuid.UUID, fn func(media.Repository, media.Asset) error) error {
	return r.db.WithTx(ctx, func(tx pgx.Tx) error {
		asset, err := r.scanAsset(tx.QueryRow(ctx, `SELECT `+assetColumns+`
			FROM media_assets WHERE id = $1 AND user_id = $2 FOR UPDATE
		`, assetID, userID))
		if err != nil {
			return err
		}
		return fn(&MediaRepository{db: r.db, q: tx}, asset)
	})
}

func (r *MediaRepository) MarkUploadFailed(ctx context.Context, userID, assetID uuid.UUID) error {
	var id uuid.UUID
	return r.q.QueryRow(ctx, `
		UPDATE media_assets SET upload_status = 'failed', multipart_id = NULL, upload_expires_at = NULL
		WHERE id = $1 AND user_id = $2 AND upload_status = 'pending'
		RETURNING id
	`, assetID, userID).Scan(&id)
}

func (r *MediaRepository) ListExpiredUploads(ctx context.Context, now time.Time, limit int) ([]media.Asset, error) {
	rows, err := r.db.Pool.Query(ctx, `SELECT `+assetColumns+`
		FROM media_assets WHERE upload_status = 'pending' AND multipart_id IS NOT NULL AND upload_expires_at <= $1
		ORDER BY upload_expires_at, id LIMIT $2
	`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var expired []media.Asset
	for rows.Next() {
		asset, err := r.scanAsset(rows)
		if err != nil {
			return nil, err
		}
		expired = append(expired, asset)
	}
	return expired, rows.Err()
}

func (r *MediaRepository) scanAsset(row rowScanner) (media.Asset, error) {
	var a media.Asset
	var metaRaw []byte
	err := row.Scan(&a.ID, &a.UserID, &a.SHA256, &a.MimeType, &a.Filename, &a.SizeBytes, &a.Bucket, &a.StorageKey, &a.ThumbnailKey, &metaRaw, &a.UploadStatus, &a.CreatedAt, &a.MultipartID, &a.UploadExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return media.Asset{}, domain.ErrNotFound
	}
	if err != nil {
		return media.Asset{}, err
	}
	_ = json.Unmarshal(metaRaw, &a.Meta)
	return a, nil
}
