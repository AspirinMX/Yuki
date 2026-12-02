package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/gif"
	_ "image/png"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	xdraw "golang.org/x/image/draw"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
)

var safeFilenameRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// Service orchestrates RustFS uploads, per-user SHA-256 dedup, image thumbnails,
// client presigned URLs, and Base64 Data URI hydration for OpenAI Responses API.
type Service struct {
	repo     Repository
	store    ObjectStore
	cache    ByteCache
	cacheTTL time.Duration
	urlTTL   time.Duration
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

// UploadDirect handles small-file direct uploads (e.g. chat photos, voice notes, small PDFs).
func (s *Service) UploadDirect(ctx context.Context, userID uuid.UUID, filename, mimeType string, data []byte) (Asset, error) {
	if len(data) == 0 {
		return Asset{}, domain.ValidationError("empty file")
	}
	if len(data) > MaxDirectUploadBytes {
		return Asset{}, domain.ValidationError("file exceeds direct upload limit (%d bytes); use presigned upload", MaxDirectUploadBytes)
	}
	cleanName := sanitizeFilename(filename)
	mimeType = strings.TrimSpace(mimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	digest := crypto.SHA256Hex(data)
	// Per-user deduplication (never cross-user, preventing existence oracle leaks).
	if existing, err := s.repo.FindByUserSHA256(ctx, userID, digest); err == nil && existing.UploadStatus == UploadStatusUploaded {
		return existing, nil
	}

	now := time.Now().UTC()
	assetID := id.New()
	storageKey := buildStorageKey(userID, assetID, cleanName, now)

	if err := s.store.PutObject(ctx, storageKey, mimeType, data); err != nil {
		return Asset{}, fmt.Errorf("store media object: %w", err)
	}

	var meta AssetMeta
	var thumbKey string
	if strings.HasPrefix(mimeType, "image/") {
		if w, h, thumbBytes, ok := buildImageThumbnail(data, 384); ok {
			meta.Width = w
			meta.Height = h
			tk := buildThumbKey(userID, assetID)
			if err := s.store.PutObject(ctx, tk, "image/jpeg", thumbBytes); err == nil {
				thumbKey = tk
			}
		}
	}

	asset, err := s.repo.CreateAsset(ctx, Asset{
		ID:           assetID,
		UserID:       userID,
		SHA256:       digest,
		MimeType:     mimeType,
		Filename:     cleanName,
		SizeBytes:    int64(len(data)),
		Bucket:       s.store.Bucket(),
		StorageKey:   storageKey,
		ThumbnailKey: thumbKey,
		Meta:         meta,
		UploadStatus: UploadStatusUploaded,
		CreatedAt:    now,
	})
	if err != nil {
		if errors.Is(err, domain.ErrConflict) {
			return s.repo.FindByUserSHA256(ctx, userID, digest)
		}
		return Asset{}, err
	}

	// Warm byte cache for immediate Step 1 Base64 hydration.
	if s.cache != nil && len(data) <= MaxBase64Bytes {
		_ = s.cache.SetCachedBytes(ctx, mediaCacheKey(asset.ID), data, s.cacheTTL)
	}
	return asset, nil
}

// InitUploadInput starts a 3-step presigned RustFS upload for large documents/media.
type InitUploadInput struct {
	Filename  string `json:"filename"`
	MimeType  string `json:"mime_type"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

func (s *Service) InitPresignedUpload(ctx context.Context, userID uuid.UUID, in InitUploadInput) (InitUploadResult, error) {
	if strings.TrimSpace(in.Filename) == "" || strings.TrimSpace(in.SHA256) == "" || in.SizeBytes <= 0 {
		return InitUploadResult{}, domain.ValidationError("filename, sha256, and positive size_bytes are required")
	}
	digest := strings.ToLower(strings.TrimSpace(in.SHA256))
	if existing, err := s.repo.FindByUserSHA256(ctx, userID, digest); err == nil && existing.UploadStatus == UploadStatusUploaded {
		return InitUploadResult{
			Asset:           existing,
			AlreadyUploaded: true,
		}, nil
	}

	cleanName := sanitizeFilename(in.Filename)
	mimeType := strings.TrimSpace(in.MimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	now := time.Now().UTC()
	assetID := id.New()
	storageKey := buildStorageKey(userID, assetID, cleanName, now)

	asset, err := s.repo.CreateAsset(ctx, Asset{
		ID:           assetID,
		UserID:       userID,
		SHA256:       digest,
		MimeType:     mimeType,
		Filename:     cleanName,
		SizeBytes:    in.SizeBytes,
		Bucket:       s.store.Bucket(),
		StorageKey:   storageKey,
		UploadStatus: UploadStatusPending,
		CreatedAt:    now,
	})
	if err != nil {
		return InitUploadResult{}, err
	}

	uploadURL, err := s.store.PresignPut(ctx, storageKey, mimeType, s.urlTTL)
	if err != nil {
		return InitUploadResult{}, fmt.Errorf("presign upload url: %w", err)
	}
	return InitUploadResult{
		Asset:     asset,
		UploadURL: uploadURL,
		ExpiresAt: now.Add(s.urlTTL),
	}, nil
}

// CompletePresignedUpload verifies the uploaded object exists in RustFS and generates thumbnails for images.
func (s *Service) CompletePresignedUpload(ctx context.Context, userID, assetID uuid.UUID) (Asset, error) {
	asset, err := s.repo.GetAsset(ctx, userID, assetID)
	if err != nil {
		return Asset{}, err
	}
	if asset.UploadStatus == UploadStatusUploaded {
		return asset, nil
	}
	size, _, err := s.store.HeadObject(ctx, asset.StorageKey)
	if err != nil {
		return Asset{}, domain.ValidationError("object not found in RustFS: %v", err)
	}

	var meta AssetMeta
	var thumbKey string
	if strings.HasPrefix(asset.MimeType, "image/") && size <= MaxDirectUploadBytes {
		if data, _, err := s.store.GetObject(ctx, asset.StorageKey); err == nil {
			if w, h, thumbBytes, ok := buildImageThumbnail(data, 384); ok {
				meta.Width = w
				meta.Height = h
				tk := buildThumbKey(userID, asset.ID)
				if err := s.store.PutObject(ctx, tk, "image/jpeg", thumbBytes); err == nil {
					thumbKey = tk
				}
			}
		}
	}
	return s.repo.MarkUploaded(ctx, userID, assetID, size, thumbKey, meta)
}

// GetClientDownloadURL returns short-lived presigned RustFS GET URLs strictly for authorized client rendering.
func (s *Service) GetClientDownloadURL(ctx context.Context, userID, assetID uuid.UUID) (DownloadURLs, error) {
	asset, err := s.repo.GetAsset(ctx, userID, assetID)
	if err != nil {
		return DownloadURLs{}, err
	}
	url, err := s.store.PresignGet(ctx, asset.StorageKey, s.urlTTL)
	if err != nil {
		return DownloadURLs{}, err
	}
	var thumbURL string
	if asset.ThumbnailKey != "" {
		thumbURL, _ = s.store.PresignGet(ctx, asset.ThumbnailKey, s.urlTTL)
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

// PrepareSandboxImport issues a short-lived (3m) read-only Presigned GET URL for importing a
// user-owned RustFS asset into an isolated sandbox (zero RustFS credentials ever enter the VM).
func (s *Service) PrepareSandboxImport(ctx context.Context, userID, assetID uuid.UUID) (downloadURL, expectedSHA256, filename string, sizeBytes int64, err error) {
	asset, err := s.repo.GetAsset(ctx, userID, assetID)
	if err != nil {
		return "", "", "", 0, err
	}
	if asset.UploadStatus != UploadStatusUploaded {
		return "", "", "", 0, domain.ValidationError("media asset %s is not uploaded", assetID.String())
	}
	u, err := s.store.PresignGet(ctx, asset.StorageKey, 3*time.Minute)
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
// Presigned PUT URL for yuki-sandboxd to stream a workspace artifact into RustFS.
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

// HydrateBase64DataURI implements agent.MediaHydrator (Platform Invariant #3):
// reads raw media bytes from hot Redis cache or RustFS and returns a strict Base64 Data URI
// (`data:<mime>;base64,...`). NEVER returns remote URLs!
func (s *Service) HydrateBase64DataURI(ctx context.Context, userID, assetID uuid.UUID) (mimeType, filename, dataURI string, err error) {
	asset, err := s.repo.GetAsset(ctx, userID, assetID)
	if err != nil {
		return "", "", "", err
	}
	if asset.UploadStatus != UploadStatusUploaded {
		return "", "", "", domain.ValidationError("media asset %s is not uploaded", assetID.String())
	}
	if asset.SizeBytes > MaxBase64Bytes {
		return "", "", "", domain.ValidationError("media asset %s exceeds max base64 size limit", assetID.String())
	}

	var raw []byte
	cacheKey := mediaCacheKey(asset.ID)
	if s.cache != nil {
		if b, hit, cerr := s.cache.GetCachedBytes(ctx, cacheKey); cerr == nil && hit {
			raw = b
		}
	}
	if raw == nil {
		data, _, gerr := s.store.GetObject(ctx, asset.StorageKey)
		if gerr != nil {
			return "", "", "", fmt.Errorf("read rustfs media %s: %w", asset.ID.String(), gerr)
		}
		raw = data
		if s.cache != nil && len(raw) <= MaxBase64Bytes {
			_ = s.cache.SetCachedBytes(ctx, cacheKey, raw, s.cacheTTL)
		}
	}

	mime := asset.MimeType
	if mime == "" {
		mime = "application/octet-stream"
	}
	encoded := base64.StdEncoding.EncodeToString(raw)
	return mime, asset.Filename, fmt.Sprintf("data:%s;base64,%s", mime, encoded), nil
}

func mediaCacheKey(assetID uuid.UUID) string {
	return "cache:media:raw:" + assetID.String()
}

func buildStorageKey(userID, assetID uuid.UUID, filename string, now time.Time) string {
	return fmt.Sprintf("users/%s/media/%04d/%02d/%s/%s",
		userID.String(), now.Year(), int(now.Month()), assetID.String(), filename)
}

func buildThumbKey(userID, assetID uuid.UUID) string {
	return fmt.Sprintf("users/%s/thumbs/%s.jpg", userID.String(), assetID.String())
}

func sanitizeFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == "/" {
		return "file.bin"
	}
	clean := safeFilenameRe.ReplaceAllString(base, "_")
	if len(clean) > 120 {
		clean = clean[len(clean)-120:]
	}
	return clean
}

func buildImageThumbnail(raw []byte, maxEdge int) (width, height int, jpegBytes []byte, ok bool) {
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, nil, false
	}
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return 0, 0, nil, false
	}
	tw, th := w, h
	if w > maxEdge || h > maxEdge {
		if w >= h {
			tw = maxEdge
			th = max(1, (h*maxEdge)/w)
		} else {
			th = maxEdge
			tw = max(1, (w*maxEdge)/h)
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, xdraw.Over, nil)

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 80}); err != nil {
		return w, h, nil, false
	}
	return w, h, buf.Bytes(), true
}
