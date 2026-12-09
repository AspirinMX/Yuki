package restic_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/restic"
)

func TestBackupRestoreAndVerify(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-restic")
	require.NoError(t, os.WriteFile(script, []byte(`#!/bin/sh
case "$1 $2" in
  "-r snapshots")
    if [ -f "$FAKE_REPO" ]; then
      echo '[]'
      exit 0
    fi
    echo 'repository does not exist' >&2
    exit 1
    ;;
esac
case "$3" in
  init)
    touch "$FAKE_REPO"
    exit 0
    ;;
  backup)
    cat > "$FAKE_INPUT"
    echo '{"message_type":"summary","snapshot_id":"snap-1","total_bytes_processed":3}'
    exit 0
    ;;
  snapshots)
    echo '[{"id":"snap-1"}]'
    exit 0
    ;;
  check)
    exit 0
    ;;
  dump)
    printf 'tar-content'
    exit 0
    ;;
esac
exit 1
`), 0o755))

	input := filepath.Join(dir, "input")
	repo := filepath.Join(dir, "repo")
	t.Setenv("FAKE_INPUT", input)
	t.Setenv("FAKE_REPO", repo)
	manager := restic.New(restic.Config{Binary: script, Endpoint: "http://rustfs:9000", Bucket: "yuki", AccessKey: "a", SecretKey: "s", CacheDir: filepath.Join(dir, "cache")})
	userID := uuid.New()

	result, err := manager.Backup(context.Background(), userID, "password", strings.NewReader("abc"))
	require.NoError(t, err)
	require.Equal(t, "snap-1", result.SnapshotID)
	require.Equal(t, int64(3), result.SizeBytes)
	require.FileExists(t, input)

	reader, err := manager.Restore(context.Background(), userID, "password")
	require.NoError(t, err)
	data, err := io.ReadAll(reader)
	require.NoError(t, err)
	require.NoError(t, reader.Close())
	require.Equal(t, "tar-content", string(data))

	require.NoError(t, manager.Verify(context.Background(), userID, "password", "snap-1"))
}
