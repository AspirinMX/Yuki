package media

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"
)

// Repository abstracts PostgreSQL persistence for media_assets.
type Repository interface {
	CreateAsset(ctx context.Context, asset Asset) (Asset, error)
	GetAsset(ctx context.Context, userID, assetID uuid.UUID) (Asset, error)
	MarkUploaded(ctx context.Context, userID, assetID uuid.UUID, sizeBytes int64, thumbKey string, meta AssetMeta) (Asset, error)
	MarkUploadFailed(ctx context.Context, userID, assetID uuid.UUID) error
	WithAssetLock(ctx context.Context, userID, assetID uuid.UUID, fn func(Repository, Asset) error) error
	ListExpiredUploads(ctx context.Context, now time.Time, limit int) ([]Asset, error)
}

// ObjectStore abstracts RustFS S3 operations without leaking AWS SDK into core.
type ObjectStore interface {
	Bucket() string
	PutObject(ctx context.Context, key, contentType string, data []byte) error
	HeadObject(ctx context.Context, key string) (int64, string, error)
	OpenObject(ctx context.Context, key string) (io.ReadCloser, error)
	PresignPut(ctx context.Context, key, contentType string, ttl time.Duration) (string, error)
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
	BeginMultipart(ctx context.Context, key, contentType string) (string, error)
	PresignPart(ctx context.Context, key, uploadID string, number int, size int64, ttl time.Duration) (SignedPart, error)
	ListParts(ctx context.Context, key, uploadID string) ([]UploadPart, error)
	CompleteMultipart(ctx context.Context, key, uploadID string, parts []UploadPart) error
	AbortMultipart(ctx context.Context, key, uploadID string) error
}

// ImageProcessor renders a bounded JPEG suitable for model input without mutating the source.
type ImageProcessor interface {
	ResizeJPEG(ctx context.Context, source io.Reader, maxEdge int) ([]byte, error)
}

// ByteCache caches visual derivative bytes in Redis to avoid repeated RustFS reads across multi-step agent loops.
type ByteCache interface {
	GetCachedBytes(ctx context.Context, key string) ([]byte, bool, error)
	SetCachedBytes(ctx context.Context, key string, data []byte, ttl time.Duration) error
}
