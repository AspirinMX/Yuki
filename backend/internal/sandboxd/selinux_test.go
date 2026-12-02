package sandboxd_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/sandboxd"
)

func TestReadRecentAVCDenials(t *testing.T) {
	// Missing file returns empty slice gracefully under non-root sandboxes.
	require.Empty(t, sandboxd.ReadRecentAVCDenials("/nonexistent/audit/log", 10))

	tmp := filepath.Join(t.TempDir(), "audit.log")
	content := "type=SYSCALL msg=audit(1:1): normal line\n" +
		"type=AVC msg=audit(1:2): avc:  denied  { read } for pid=10 comm=\"cat\" path=\"/etc/shadow\" tclass=file\n" +
		"type=AVC msg=audit(1:3): avc:  denied  { connect } for pid=11 comm=\"curl\" tclass=tcp_socket\n"
	require.NoError(t, os.WriteFile(tmp, []byte(content), 0o600))

	got := sandboxd.ReadRecentAVCDenials(tmp, 1)
	require.Len(t, got, 1)
	require.Contains(t, got[0], `comm="curl"`)

	all := sandboxd.ReadRecentAVCDenials(tmp, 10)
	require.Len(t, all, 2)
}
