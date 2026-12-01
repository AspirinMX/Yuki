package media

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Repository abstracts PostgreSQL persistence for media_assets.
type Repository interface {
	FindByUserSHA256(ctx context.Context, userID uuid.UUID, sha256 string) (Asset, error)
	CreateAsset(ctx context.Context, asset Asset) (Asset, error)
	GetAsset(ctx context.Context, userID, assetID uuid.UUID) (Asset, error)
	MarkUploaded(ctx context.Context, userID, assetID uuid.UUID, sizeBytes int64, thumbKey string, meta AssetMeta) (Asset, error)
}

// ObjectStore abstracts RustFS S3 operations without leaking AWS SDK into core.
type ObjectStore interface {
	Bucket() string
	PutObject(ctx context.Context, key, contentType string, data []byte) error
	GetObject(ctx context.Context, key string) ([]byte, string, error)
	HeadObject(ctx context.Context, key string) (int64, string, error)
	PresignPut(ctx context.Context, key, contentType string, ttl time.Duration) (string, error)
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// ByteCache caches raw object bytes in Redis to avoid repeated RustFS reads across multi-step agent loops.
type ByteCache interface {
	GetCachedBytes(ctx context.Context, key string) ([]byte, bool, error)
	SetCachedBytes(ctx context.Context, key string, data []byte, ttl time.Duration) error
}
