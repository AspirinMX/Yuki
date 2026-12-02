package media_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/pkg/id"
)

type memMediaRepo struct {
	mu     sync.Mutex
	assets map[uuid.UUID]media.Asset
}

func newMemMediaRepo() *memMediaRepo {
	return &memMediaRepo{assets: make(map[uuid.UUID]media.Asset)}
}

func (m *memMediaRepo) FindByUserSHA256(ctx context.Context, userID uuid.UUID, sha string) (media.Asset, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.assets {
		if a.UserID == userID && a.SHA256 == sha {
			return a, nil
		}
	}
	return media.Asset{}, domain.ErrNotFound
}

func (m *memMediaRepo) CreateAsset(ctx context.Context, a media.Asset) (media.Asset, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.assets[a.ID] = a
	return a, nil
}

func (m *memMediaRepo) GetAsset(ctx context.Context, userID, assetID uuid.UUID) (media.Asset, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.assets[assetID]
	if !ok || a.UserID != userID {
		return media.Asset{}, domain.ErrNotFound
	}
	return a, nil
}

func (m *memMediaRepo) MarkUploaded(ctx context.Context, userID, assetID uuid.UUID, sizeBytes int64, thumbKey string, meta media.AssetMeta) (media.Asset, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.assets[assetID]
	if !ok || a.UserID != userID {
		return media.Asset{}, domain.ErrNotFound
	}
	a.UploadStatus = media.UploadStatusUploaded
	a.SizeBytes = sizeBytes
	a.ThumbnailKey = thumbKey
	a.Meta = meta
	m.assets[assetID] = a
	return a, nil
}

type memObjectStore struct {
	mu      sync.Mutex
	objects map[string][]byte
	gets    atomic.Int32
}

func newMemObjectStore() *memObjectStore {
	return &memObjectStore{objects: make(map[string][]byte)}
}
func (s *memObjectStore) Bucket() string { return "yuki-media" }
func (s *memObjectStore) PutObject(ctx context.Context, key, contentType string, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.objects[key] = append([]byte(nil), data...)
	return nil
}
func (s *memObjectStore) GetObject(ctx context.Context, key string) ([]byte, string, error) {
	s.gets.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.objects[key]
	if !ok {
		return nil, "", domain.ErrNotFound
	}
	return b, "application/octet-stream", nil
}
func (s *memObjectStore) HeadObject(ctx context.Context, key string) (int64, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, ok := s.objects[key]
	if !ok {
		return 0, "", domain.ErrNotFound
	}
	return int64(len(b)), "application/octet-stream", nil
}
func (s *memObjectStore) PresignPut(ctx context.Context, key, contentType string, ttl time.Duration) (string, error) {
	return "http://rustfs.local/put/" + key, nil
}
func (s *memObjectStore) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	return "http://rustfs.local/get/" + key, nil
}

type memByteCache struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (c *memByteCache) GetCachedBytes(ctx context.Context, key string) ([]byte, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.data[key]
	return v, ok, nil
}
func (c *memByteCache) SetCachedBytes(ctx context.Context, key string, data []byte, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.data == nil {
		c.data = make(map[string][]byte)
	}
	c.data[key] = append([]byte(nil), data...)
	return nil
}

func makeTestPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 50, G: 120, B: 220, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestDirectUploadDedupIsolationAndBase64Hydration(t *testing.T) {
	ctx := context.Background()
	repo := newMemMediaRepo()
	store := newMemObjectStore()
	cache := &memByteCache{}
	svc := media.NewService(repo, store, cache)

	userA := id.New()
	userB := id.New()
	pngBytes := makeTestPNG(600, 300)

	assetA, err := svc.UploadDirect(ctx, userA, "screen shot.png", "image/png", pngBytes)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(assetA.StorageKey, "users/"+userA.String()+"/media/"))
	require.NotEmpty(t, assetA.ThumbnailKey)
	require.Equal(t, 600, assetA.Meta.Width)
	require.Equal(t, 300, assetA.Meta.Height)

	// Per-user dedup: uploading same PNG again for userA returns same asset.
	dupA, err := svc.UploadDirect(ctx, userA, "another.png", "image/png", pngBytes)
	require.NoError(t, err)
	require.Equal(t, assetA.ID, dupA.ID)

	// Cross-user isolation: userB cannot hydrate or download userA's asset!
	_, _, _, err = svc.HydrateBase64DataURI(ctx, userB, assetA.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)

	// HydrateBase64DataURI returns strict data:<mime>;base64,... (served from warm cache, 0 RustFS reads!).
	mime, filename, dataURI, err := svc.HydrateBase64DataURI(ctx, userA, assetA.ID)
	require.NoError(t, err)
	require.Equal(t, "image/png", mime)
	require.Equal(t, "screen_shot.png", filename)
	require.Equal(t, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(pngBytes), dataURI)
	require.Equal(t, int32(0), store.gets.Load())

	// Same file uploaded by userB creates an isolated asset under userB's prefix.
	assetB, err := svc.UploadDirect(ctx, userB, "copy.png", "image/png", pngBytes)
	require.NoError(t, err)
	require.NotEqual(t, assetA.ID, assetB.ID)
	require.True(t, strings.HasPrefix(assetB.StorageKey, "users/"+userB.String()+"/media/"))
}
