package media

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

const uploadSessionTTL = 24 * time.Hour

type InitUploadInput struct {
	Filename  string `json:"filename"`
	MimeType  string `json:"mime_type"`
	SizeBytes int64  `json:"size_bytes"`
}

func (s *Service) InitPresignedUpload(ctx context.Context, userID uuid.UUID, in InitUploadInput) (InitUploadResult, error) {
	if strings.TrimSpace(in.Filename) == "" || in.SizeBytes <= 0 || in.SizeBytes > MaxUploadBytes {
		return InitUploadResult{}, domain.ValidationError("filename and file size between 1 and %d bytes are required", MaxUploadBytes)
	}
	filename := displayFilename(in.Filename)
	mimeType := "application/octet-stream"
	if strings.TrimSpace(in.MimeType) != "" {
		parsed, _, err := mime.ParseMediaType(in.MimeType)
		if err != nil {
			return InitUploadResult{}, domain.ValidationError("invalid media MIME type")
		}
		mimeType = parsed
	}
	if mimeType == "application/octet-stream" {
		if detected, _, err := mime.ParseMediaType(mime.TypeByExtension(filepath.Ext(filename))); err == nil {
			mimeType = detected
		}
	}
	now := time.Now().UTC()
	expiresAt := now.Add(uploadSessionTTL)
	assetID := id.New()
	storageKey := buildStorageKey(userID, assetID, sanitizeFilename(filename), now)
	multipartID, err := s.store.BeginMultipart(ctx, storageKey, mimeType)
	if err != nil {
		return InitUploadResult{}, fmt.Errorf("begin multipart upload: %w", err)
	}
	asset, err := s.repo.CreateAsset(ctx, Asset{
		ID: assetID, UserID: userID, SHA256: "pending:" + assetID.String(), MimeType: mimeType,
		Filename: filename, SizeBytes: in.SizeBytes, Bucket: s.store.Bucket(),
		StorageKey: storageKey, MultipartID: multipartID, UploadExpiresAt: &expiresAt,
		UploadStatus: UploadStatusPending, CreatedAt: now,
	})
	if err != nil {
		// Reconcile an uncertain insert through normal expiry cleanup if the row was committed.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return InitUploadResult{}, errors.Join(err, s.store.AbortMultipart(cleanup, storageKey, multipartID))
	}
	return InitUploadResult{Asset: asset, PartBytes: UploadPartBytes, ExpiresAt: expiresAt}, nil
}

func displayFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	name = name[strings.LastIndex(name, "/")+1:]
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, name))
	if name == "" || name == "." || name == ".." {
		return "file.bin"
	}
	chars := []rune(name)
	if len(chars) > 120 {
		return string(chars[len(chars)-120:])
	}
	return name
}

func (s *Service) SignUploadPart(ctx context.Context, userID, assetID uuid.UUID, number int) (SignedPart, error) {
	asset, err := s.repo.GetAsset(ctx, userID, assetID)
	if err != nil {
		return SignedPart{}, err
	}
	if err := checkPendingUpload(asset); err != nil {
		return SignedPart{}, err
	}
	size := expectedPartSize(asset.SizeBytes, number)
	if size == 0 {
		return SignedPart{}, domain.ValidationError("invalid upload part number")
	}
	return s.store.PresignPart(ctx, asset.StorageKey, asset.MultipartID, number, size, min(s.urlTTL, time.Until(*asset.UploadExpiresAt)))
}

func checkPendingUpload(asset Asset) error {
	if asset.UploadStatus != UploadStatusPending || asset.MultipartID == "" || asset.UploadExpiresAt == nil {
		return domain.ValidationError("media asset has no pending multipart upload")
	}
	if !time.Now().Before(*asset.UploadExpiresAt) {
		return domain.ValidationError("upload session expired")
	}
	return nil
}

func partCount(size int64) int {
	return int((size + UploadPartBytes - 1) / UploadPartBytes)
}

func expectedPartSize(size int64, number int) int64 {
	if number < 1 || number > partCount(size) {
		return 0
	}
	return min(UploadPartBytes, size-int64(number-1)*UploadPartBytes)
}

func (s *Service) CompletePresignedUpload(ctx context.Context, userID, assetID uuid.UUID) (Asset, error) {
	var result Asset
	err := s.repo.WithAssetLock(ctx, userID, assetID, func(repo Repository, asset Asset) error {
		if asset.UploadStatus == UploadStatusUploaded {
			result = asset
			return nil
		}
		if err := checkPendingUpload(asset); err != nil {
			return err
		}
		parts, err := s.store.ListParts(ctx, asset.StorageKey, asset.MultipartID)
		if err == nil {
			if len(parts) != partCount(asset.SizeBytes) {
				return domain.ValidationError("upload parts are missing")
			}
			slices.SortFunc(parts, func(a, b UploadPart) int { return a.Number - b.Number })
			for i, part := range parts {
				number := i + 1
				if part.Number != number || part.Size != expectedPartSize(asset.SizeBytes, number) || part.ETag == "" {
					return domain.ValidationError("invalid uploaded part %d", number)
				}
			}
			err = s.store.CompleteMultipart(ctx, asset.StorageKey, asset.MultipartID, parts)
		}
		// A previous completion can have reached RustFS before the database committed.
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		size, _, err := s.store.HeadObject(ctx, asset.StorageKey)
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ValidationError("uploaded object is missing")
		}
		if err != nil {
			return err
		}
		if size != asset.SizeBytes {
			return domain.ValidationError("uploaded object size differs from declared size")
		}
		result, err = repo.MarkUploaded(ctx, userID, assetID, size, "", AssetMeta{})
		return err
	})
	return result, err
}

func (s *Service) AbortPresignedUpload(ctx context.Context, userID, assetID uuid.UUID) error {
	return s.repo.WithAssetLock(ctx, userID, assetID, func(repo Repository, asset Asset) error {
		if asset.UploadStatus != UploadStatusPending || asset.MultipartID == "" {
			return nil
		}
		err := s.store.AbortMultipart(ctx, asset.StorageKey, asset.MultipartID)
		if errors.Is(err, domain.ErrNotFound) {
			size, _, headErr := s.store.HeadObject(ctx, asset.StorageKey)
			if headErr == nil && size == asset.SizeBytes {
				_, err := repo.MarkUploaded(ctx, userID, assetID, size, "", AssetMeta{})
				return err
			}
			if headErr != nil && !errors.Is(headErr, domain.ErrNotFound) {
				return headErr
			}
		} else if err != nil {
			return err
		}
		return repo.MarkUploadFailed(ctx, userID, assetID)
	})
}

func (s *Service) SweepExpiredUploads(ctx context.Context) error {
	assets, err := s.repo.ListExpiredUploads(ctx, time.Now().UTC(), 100)
	if err != nil {
		return err
	}
	for _, asset := range assets {
		if ctx.Err() != nil {
			return errors.Join(err, ctx.Err())
		}
		err = errors.Join(err, s.AbortPresignedUpload(ctx, asset.UserID, asset.ID))
	}
	return err
}

func (s *Service) CompleteSandboxExport(ctx context.Context, userID, assetID uuid.UUID) (Asset, error) {
	asset, err := s.repo.GetAsset(ctx, userID, assetID)
	if err != nil || asset.UploadStatus == UploadStatusUploaded {
		return asset, err
	}
	if asset.UploadStatus != UploadStatusPending || asset.MultipartID != "" ||
		!strings.HasPrefix(asset.StorageKey, "users/"+userID.String()+"/sandbox-exports/") {
		return Asset{}, domain.ValidationError("media asset has no pending sandbox export")
	}
	size, _, err := s.store.HeadObject(ctx, asset.StorageKey)
	if err != nil {
		return Asset{}, fmt.Errorf("verify sandbox export: %w", err)
	}
	return s.repo.MarkUploaded(ctx, userID, assetID, size, "", AssetMeta{})
}
