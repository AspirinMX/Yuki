package media_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/adapter/rustfs"
	"github.com/AspirinMX/yuki/internal/adapter/visionimage"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/pkg/id"
)

// The integration test uses an isolated PostgreSQL database and RustFS bucket.
func TestMultipartUploadAndOriginalImport(t *testing.T) {
	dbURL, endpoint := os.Getenv("YUKI_TEST_MEDIA_DB"), os.Getenv("YUKI_TEST_MEDIA_RUSTFS")
	if dbURL == "" || endpoint == "" {
		t.Skip("set YUKI_TEST_MEDIA_DB and YUKI_TEST_MEDIA_RUSTFS for integration coverage")
	}
	ctx := t.Context()
	db, err := postgres.Open(ctx, dbURL)
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.Migrate(ctx, "up"))

	owner := id.New()
	other := id.New()
	for _, uid := range []string{owner.String(), other.String()} {
		_, err := db.Pool.Exec(ctx, "INSERT INTO users (id, email, username, password_hash) VALUES ($1, $2, $2, 'test')", uid, uid)
		require.NoError(t, err)
	}
	store, err := rustfs.New(ctx, rustfs.Config{
		Endpoint:  endpoint,
		AccessKey: os.Getenv("YUKI_TEST_MEDIA_ACCESS_KEY"),
		SecretKey: os.Getenv("YUKI_TEST_MEDIA_SECRET_KEY"),
		Bucket:    "yuki-test-media",
	})
	require.NoError(t, err)
	require.NoError(t, store.EnsureBucket(ctx))
	repo := postgres.NewMediaRepository(db)
	svc := media.NewService(repo, store, nil).WithImageProcessor(visionimage.NewProcessor())

	_, err = svc.InitPresignedUpload(ctx, owner, media.InitUploadInput{Filename: "too-big.bin", SizeBytes: media.MaxUploadBytes + 1})
	require.Error(t, err)

	t.Run("checks manifest, ownership, cancel and expiry", func(t *testing.T) {
		session, err := svc.InitPresignedUpload(ctx, owner, media.InitUploadInput{Filename: "part.bin", SizeBytes: 10})
		require.NoError(t, err)
		aid := session.Asset.ID
		_, err = svc.GetUploadedAsset(ctx, owner, aid)
		require.Error(t, err)
		_, err = svc.SignUploadPart(ctx, other, aid, 1)
		require.ErrorIs(t, err, domain.ErrNotFound)
		_, err = svc.SignUploadPart(ctx, owner, aid, 2)
		require.Error(t, err)
		_, err = svc.CompletePresignedUpload(ctx, owner, aid)
		require.Error(t, err)
		signed, err := svc.SignUploadPart(ctx, owner, aid, 1)
		require.NoError(t, err)
		parsed, err := url.Parse(signed.URL)
		require.NoError(t, err)
		require.Contains(t, parsed.Query().Get("X-Amz-SignedHeaders"), "content-length")
		require.GreaterOrEqual(t, putPart(t, signed, []byte("short")), 400)
		require.NoError(t, svc.AbortPresignedUpload(ctx, owner, aid))
		require.NoError(t, svc.AbortPresignedUpload(ctx, owner, aid))
		asset, err := svc.GetAsset(ctx, owner, aid)
		require.NoError(t, err)
		require.Equal(t, media.UploadStatusFailed, asset.UploadStatus)

		session, err = svc.InitPresignedUpload(ctx, owner, media.InitUploadInput{Filename: "expired.mp4", SizeBytes: 10})
		require.NoError(t, err)
		_, err = db.Pool.Exec(ctx, "UPDATE media_assets SET upload_expires_at = now() - interval '1 minute' WHERE id = $1", session.Asset.ID)
		require.NoError(t, err)
		require.NoError(t, svc.SweepExpiredUploads(ctx))
		asset, err = svc.GetAsset(ctx, owner, session.Asset.ID)
		require.NoError(t, err)
		require.Equal(t, media.UploadStatusFailed, asset.UploadStatus)
	})

	t.Run("completes multiple parts with a short last part", func(t *testing.T) {
		session, err := svc.InitPresignedUpload(ctx, owner, media.InitUploadInput{
			Filename: "two-parts.bin", SizeBytes: media.UploadPartBytes + 3,
		})
		require.NoError(t, err)
		aid := session.Asset.ID
		defer func() {
			_ = svc.AbortPresignedUpload(ctx, owner, aid)
			_ = store.DeleteObject(ctx, session.Asset.StorageKey)
		}()
		first, err := svc.SignUploadPart(ctx, owner, aid, 1)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, putPart(t, first, make([]byte, media.UploadPartBytes)))
		_, err = svc.CompletePresignedUpload(ctx, owner, aid)
		require.ErrorContains(t, err, "parts are missing")
		last, err := svc.SignUploadPart(ctx, owner, aid, 2)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, putPart(t, last, []byte("end")))
		asset, err := svc.CompletePresignedUpload(ctx, owner, aid)
		require.NoError(t, err)
		require.Equal(t, int64(media.UploadPartBytes+3), asset.SizeBytes)
	})

	t.Run("model JPEG and original PNG", func(t *testing.T) {
		if _, err := exec.LookPath("vips"); err != nil {
			t.Skip("libvips CLI is required for image integration coverage")
		}
		for _, dimensions := range []image.Point{{X: 4800, Y: 1800}, {X: 1800, Y: 4800}} {
			var original bytes.Buffer
			require.NoError(t, png.Encode(&original, image.NewGray(image.Rectangle{Max: dimensions})))
			asset, err := svc.InitPresignedUpload(ctx, owner, media.InitUploadInput{Filename: "图 像.png", MimeType: "image/png", SizeBytes: int64(original.Len())})
			require.NoError(t, err)
			aid := asset.Asset.ID
			signed, err := svc.SignUploadPart(ctx, owner, aid, 1)
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, putPart(t, signed, original.Bytes()))
			finalized, err := svc.CompletePresignedUpload(ctx, owner, aid)
			require.NoError(t, err)
			defer func() {
				_ = store.DeleteObject(ctx, finalized.StorageKey)
				_ = store.DeleteObject(ctx, finalized.StorageKey+".vision-4000-v1.jpg")
			}()
			_, _, _, err = svc.HydrateBase64DataURI(ctx, other, aid)
			require.ErrorIs(t, err, domain.ErrNotFound)
			mime, filename, dataURI, err := svc.HydrateBase64DataURI(ctx, owner, aid)
			require.NoError(t, err)
			require.Equal(t, "image/jpeg", mime)
			require.Equal(t, "图 像.png", filename)
			encoded, ok := strings.CutPrefix(dataURI, "data:image/jpeg;base64,")
			require.True(t, ok)
			derived, err := base64.StdEncoding.DecodeString(encoded)
			require.NoError(t, err)
			dims, err := jpeg.DecodeConfig(bytes.NewReader(derived))
			require.NoError(t, err)
			require.Equal(t, image.Point{X: dimensions.X * 4000 / 4800, Y: dimensions.Y * 4000 / 4800}, image.Point{X: dims.Width, Y: dims.Height})
			// A second hydration can use the saved copy with the processor disabled.
			_, _, replay, err := media.NewService(repo, store, nil).HydrateBase64DataURI(ctx, owner, aid)
			require.NoError(t, err)
			require.Equal(t, dataURI, replay)

			link, digest, _, size, err := svc.PrepareSandboxImport(ctx, owner, aid)
			require.NoError(t, err)
			workspace := t.TempDir()
			imported, err := importSandboxFile(link, filepath.Join(workspace, "raw.png"), digest, &size)
			require.NoError(t, err)
			require.Equal(t, int64(original.Len()), imported.SizeBytes)
			data, err := os.ReadFile(workspace + "/raw.png")
			require.NoError(t, err)
			require.Equal(t, original.Bytes(), data)
		}
	})

	t.Run("2 GiB upload and sandbox import", func(t *testing.T) {
		if os.Getenv("YUKI_TEST_MEDIA_LARGE") != "1" {
			t.Skip("set YUKI_TEST_MEDIA_LARGE=1 to transfer a full 2 GiB")
		}
		session, err := svc.InitPresignedUpload(ctx, owner, media.InitUploadInput{Filename: "original.bin", SizeBytes: media.MaxUploadBytes})
		require.NoError(t, err)
		aid := session.Asset.ID
		defer func() {
			_ = svc.AbortPresignedUpload(ctx, owner, aid)
			_ = store.DeleteObject(ctx, session.Asset.StorageKey)
		}()
		require.Equal(t, int64(media.UploadPartBytes), session.PartBytes)
		part := make([]byte, media.UploadPartBytes)
		digest := sha256.New()
		for i := 1; i <= media.MaxUploadBytes/media.UploadPartBytes; i++ {
			part[0], part[len(part)-1] = byte(i), byte(i+1)
			_, _ = digest.Write(part)
			signed, err := svc.SignUploadPart(ctx, owner, aid, i)
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, putPart(t, signed, part), "part %d", i)
		}

		// Model a worker or request dying after RustFS assembles the object.
		parts, err := store.ListParts(ctx, session.Asset.StorageKey, session.Asset.MultipartID)
		require.NoError(t, err)
		require.NoError(t, store.CompleteMultipart(ctx, session.Asset.StorageKey, session.Asset.MultipartID, parts))
		finalized, err := svc.CompletePresignedUpload(ctx, owner, aid)
		require.NoError(t, err)
		require.Equal(t, int64(media.MaxUploadBytes), finalized.SizeBytes)
		_, err = svc.CompletePresignedUpload(ctx, owner, aid)
		require.NoError(t, err)
		_, _, _, err = svc.HydrateBase64DataURI(ctx, owner, aid)
		require.Error(t, err)
		link, _, _, size, err := svc.PrepareSandboxImport(ctx, owner, aid)
		require.NoError(t, err)
		imported, err := importSandboxFile(link, filepath.Join(t.TempDir(), "raw.bin"), "", &size)
		require.NoError(t, err)
		require.Equal(t, size, imported.SizeBytes)
		require.Equal(t, hex.EncodeToString(digest.Sum(nil)), imported.SHA256)
	})
}

type importedFile struct {
	SizeBytes int64
	SHA256    string
}

func importSandboxFile(rawURL, target, expectedSHA string, expectedSize *int64) (importedFile, error) {
	resp, err := http.Get(rawURL)
	if err != nil {
		return importedFile{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return importedFile{}, fmt.Errorf("download %s: status %d", rawURL, resp.StatusCode)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return importedFile{}, err
	}
	if expectedSize != nil && int64(len(data)) != *expectedSize {
		return importedFile{}, fmt.Errorf("size %d != expected %d", len(data), *expectedSize)
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	if expectedSHA != "" && digest != expectedSHA {
		return importedFile{}, fmt.Errorf("sha256 mismatch")
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return importedFile{}, err
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return importedFile{}, err
	}
	return importedFile{SizeBytes: int64(len(data)), SHA256: digest}, nil
}

func putPart(t *testing.T, signed media.SignedPart, data []byte) int {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, signed.URL, bytes.NewReader(data))
	require.NoError(t, err)
	for name, value := range signed.Headers {
		req.Header.Set(name, value)
	}
	response, err := (&http.Client{Timeout: time.Minute}).Do(req)
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	if response.StatusCode != http.StatusOK {
		t.Logf("RustFS PUT status %d: %s", response.StatusCode, body)
	}
	return response.StatusCode
}
