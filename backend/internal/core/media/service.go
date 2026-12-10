package media

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

var safeFilenameRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// Service orchestrates RustFS uploads and image derivatives,
// client presigned URLs, and Base64 Data URI hydration for OpenAI Responses API.
type Service struct {
	repo     Repository
	store    ObjectStore
	cache    ByteCache
	cacheTTL time.Duration
	urlTTL   time.Duration
	images   ImageProcessor
}

// NewService constructs a media Service.
func NewService(repo Repository, store ObjectStore, cache ByteCache) *Service {
	return &Service{
		repo:     repo,
		store:    store,
		cache:    cache,
		cacheTTL: 10 * time.Minute,
		urlTTL:   15 * time.Minute,
	}
}

// GetClientDownloadURL returns short-lived presigned RustFS GET URLs strictly for authorized client rendering.
func (s *Service) GetClientDownloadURL(ctx context.Context, userID, assetID uuid.UUID) (DownloadURLs, error) {
	asset, err := s.GetUploadedAsset(ctx, userID, assetID)
	if err != nil {
		return DownloadURLs{}, err
	}
	url, err := s.store.PresignGet(ctx, asset.StorageKey, s.urlTTL)
	if err != nil {
		return DownloadURLs{}, err
	}
	thumbKey := asset.ThumbnailKey
	if thumbKey == "" && isImage(asset.MimeType) {
		if _, _, err := s.store.HeadObject(ctx, visionKey(asset)); err == nil {
			thumbKey = visionKey(asset)
		}
	}
	var thumbURL string
	if thumbKey != "" {
		thumbURL, _ = s.store.PresignGet(ctx, thumbKey, s.urlTTL)
	}
	return DownloadURLs{
		AssetID:      asset.ID,
		URL:          url,
		ThumbnailURL: thumbURL,
		ExpiresAt:    time.Now().UTC().Add(s.urlTTL),
	}, nil
}

// GetAsset returns metadata for a user-owned RustFS media asset.
func (s *Service) GetAsset(ctx context.Context, userID, assetID uuid.UUID) (Asset, error) {
	return s.repo.GetAsset(ctx, userID, assetID)
}

func (s *Service) GetUploadedAsset(ctx context.Context, userID, assetID uuid.UUID) (Asset, error) {
	asset, err := s.repo.GetAsset(ctx, userID, assetID)
	if err != nil {
		return Asset{}, err
	}
	if asset.UploadStatus != UploadStatusUploaded {
		return Asset{}, domain.ValidationError("media asset %s is not uploaded", assetID)
	}
	return asset, nil
}

// PrepareSandboxImport issues a short-lived read-only Presigned GET URL for importing a
// user-owned RustFS asset into an isolated sandbox (zero RustFS credentials ever enter the VM).
func (s *Service) PrepareSandboxImport(ctx context.Context, userID, assetID uuid.UUID) (downloadURL, expectedSHA256, filename string, sizeBytes int64, err error) {
	asset, err := s.GetUploadedAsset(ctx, userID, assetID)
	if err != nil {
		return "", "", "", 0, err
	}
	u, err := s.store.PresignGet(ctx, asset.StorageKey, s.urlTTL)
	if err != nil {
		return "", "", "", 0, fmt.Errorf("presign sandbox import url: %w", err)
	}
	sha := asset.SHA256
	if strings.HasPrefix(sha, "pending:") {
		sha = ""
	}
	return u, sha, asset.Filename, asset.SizeBytes, nil
}

// PrepareSandboxExport creates a pending media_assets row and issues a short-lived (3m) single-object
// Presigned PUT URL for the desktop sandbox to stream an artifact into RustFS.
func (s *Service) PrepareSandboxExport(ctx context.Context, userID uuid.UUID, filename, mimeType string) (Asset, string, error) {
	cleanName := sanitizeFilename(filename)
	ct := strings.TrimSpace(mimeType)
	if ct == "" {
		ct = "application/octet-stream"
	}
	now := time.Now().UTC()
	assetID := id.New()
	storageKey := fmt.Sprintf("users/%s/sandbox-exports/%s/%s", userID.String(), assetID.String(), cleanName)

	asset, err := s.repo.CreateAsset(ctx, Asset{
		ID:           assetID,
		UserID:       userID,
		SHA256:       "pending:" + assetID.String(),
		MimeType:     ct,
		Filename:     cleanName,
		SizeBytes:    0,
		Bucket:       s.store.Bucket(),
		StorageKey:   storageKey,
		UploadStatus: UploadStatusPending,
		CreatedAt:    now,
	})
	if err != nil {
		return Asset{}, "", err
	}
	putURL, err := s.store.PresignPut(ctx, storageKey, ct, 3*time.Minute)
	if err != nil {
		return Asset{}, "", fmt.Errorf("presign sandbox export url: %w", err)
	}
	return asset, putURL, nil
}

// StoreSandboxExport uploads a sandbox artifact directly via the internal
// object store client (avoiding chunked-encoding presigned PUT rejections) and
// records the completed media_assets row.
func (s *Service) StoreSandboxExport(ctx context.Context, userID uuid.UUID, filename, mimeType string, data []byte) (Asset, error) {
	if len(data) == 0 || int64(len(data)) > MaxUploadBytes {
		return Asset{}, domain.ValidationError("exported file size must be between 1 and %d bytes", MaxUploadBytes)
	}
	cleanName := sanitizeFilename(filename)
	ct := strings.TrimSpace(mimeType)
	if ct == "" {
		ct = "application/octet-stream"
	}
	now := time.Now().UTC()
	assetID := id.New()
	storageKey := fmt.Sprintf("users/%s/sandbox-exports/%s/%s", userID.String(), assetID.String(), cleanName)

	if err := s.store.PutObject(ctx, storageKey, ct, data); err != nil {
		return Asset{}, fmt.Errorf("upload sandbox export: %w", err)
	}
	return s.repo.CreateAsset(ctx, Asset{
		ID:           assetID,
		UserID:       userID,
		SHA256:       "pending:" + assetID.String(),
		MimeType:     ct,
		Filename:     cleanName,
		SizeBytes:    int64(len(data)),
		Bucket:       s.store.Bucket(),
		StorageKey:   storageKey,
		UploadStatus: UploadStatusUploaded,
		CreatedAt:    now,
	})
}

func buildStorageKey(userID, assetID uuid.UUID, filename string, now time.Time) string {
	return fmt.Sprintf("users/%s/media/%04d/%02d/%s/%s",
		userID.String(), now.Year(), int(now.Month()), assetID.String(), filename)
}

func sanitizeFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == ".." || base == "/" {
		return "file.bin"
	}
	clean := safeFilenameRe.ReplaceAllString(base, "_")
	if len(clean) > 120 {
		clean = clean[len(clean)-120:]
	}
	return clean
}
