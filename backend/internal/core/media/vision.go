package media

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
)

func (s *Service) WithImageProcessor(images ImageProcessor) *Service {
	s.images = images
	return s
}

func isImage(mimeType string) bool {
	return strings.HasPrefix(strings.ToLower(mimeType), "image/")
}

func visionKey(asset Asset) string {
	return asset.StorageKey + ".vision-4000-v1.jpg"
}

func (s *Service) HydrateBase64DataURI(ctx context.Context, userID, assetID uuid.UUID) (string, string, string, error) {
	asset, err := s.GetUploadedAsset(ctx, userID, assetID)
	if err != nil {
		return "", "", "", err
	}
	if !isImage(asset.MimeType) {
		return "", "", "", domain.ValidationError("media asset is not an image")
	}
	key := visionKey(asset)
	cacheKey := "cache:media:vision-4000-v1:" + asset.ID.String()
	if s.cache != nil {
		if data, hit, err := s.cache.GetCachedBytes(ctx, cacheKey); err == nil && hit {
			return "image/jpeg", asset.Filename, jpegDataURI(data), nil
		}
	}
	data, err := s.readVisionImage(ctx, asset, key)
	if err != nil {
		return "", "", "", err
	}
	if s.cache != nil {
		_ = s.cache.SetCachedBytes(ctx, cacheKey, data, s.cacheTTL)
	}
	return "image/jpeg", asset.Filename, jpegDataURI(data), nil
}

func jpegDataURI(data []byte) string {
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)
}

func (s *Service) readVisionImage(ctx context.Context, asset Asset, key string) ([]byte, error) {
	saved, err := s.store.OpenObject(ctx, key)
	if err == nil {
		defer saved.Close()
		data, err := io.ReadAll(io.LimitReader(saved, MaxVisionBytes+1))
		if len(data) > MaxVisionBytes {
			return nil, domain.ValidationError("model image exceeds size limit")
		}
		return data, err
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}
	if s.images == nil || asset.SizeBytes > MaxUploadBytes {
		return nil, domain.ValidationError("image processing unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	original, err := s.store.OpenObject(ctx, asset.StorageKey)
	if err != nil {
		return nil, err
	}
	defer original.Close()
	data, err := s.images.ResizeJPEG(ctx, io.LimitReader(original, MaxUploadBytes+1), MaxVisionEdge)
	if err != nil {
		return nil, fmt.Errorf("prepare model image: %w", err)
	}
	if len(data) == 0 || len(data) > MaxVisionBytes {
		return nil, domain.ValidationError("model image exceeds size limit")
	}
	if err := s.store.PutObject(ctx, key, "image/jpeg", data); err != nil {
		return nil, fmt.Errorf("store model image: %w", err)
	}
	return data, nil
}
