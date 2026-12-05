package cubesandbox_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/cubesandbox"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
	"github.com/AspirinMX/yuki/internal/sandboxd"
)

func TestCubeSandboxClientEndToEndWithRealSandboxd(t *testing.T) {
	// 1. Mock CubeSandbox control plane (Create / Pause / Resume / Delete).
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "cube-api-key", r.Header.Get("X-API-Key"))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/sandboxes":
			var body struct {
				Lifecycle struct {
					OnTimeout  string `json:"onTimeout"`
					AutoResume bool   `json:"autoResume"`
				} `json:"lifecycle"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			require.Equal(t, "pause", body.Lifecycle.OnTimeout)
			require.False(t, body.Lifecycle.AutoResume)
			_ = json.NewEncoder(w).Encode(map[string]string{"sandboxID": "vm_abc123"})
		case r.Method == http.MethodGet && r.URL.Path == "/sandboxes/vm_abc123":
			_ = json.NewEncoder(w).Encode(map[string]string{"state": sandbox.StatusRunning})
		case r.Method == http.MethodGet && r.URL.Path == "/sandboxes/vm_unavailable":
			w.WriteHeader(http.StatusServiceUnavailable)
		case r.Method == http.MethodPost && r.URL.Path == "/sandboxes/vm_abc123/pause":
			_ = json.NewEncoder(w).Encode(map[string]string{"snapshotID": "snap_99"})
		case r.Method == http.MethodPost && r.URL.Path == "/sandboxes/vm_abc123/resume":
			_ = json.NewEncoder(w).Encode(map[string]string{"sandboxID": "vm_abc123"})
		case r.Method == http.MethodDelete && r.URL.Path == "/sandboxes/vm_abc123":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer apiSrv.Close()

	// 2. Real yuki-sandboxd mounted behind a simulated CubeProxy path router (/sandbox/{id}/{port}/...).
	root := t.TempDir()
	shells, err := sandboxd.NewShellManager(sandboxd.ShellConfig{WorkspaceRoot: root, TempDir: t.TempDir(), ShellUID: -1, ShellGID: -1})
	require.NoError(t, err)
	defer shells.CloseAll()

	browser := sandboxd.NewBrowserManager(shells, "/unused/obscura", "", os.Geteuid()+1, 1000)
	guestSrv := sandboxd.NewServer("vm-token-xyz", shells, sandboxd.NewFileManager(root)).WithBrowser(browser)
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefix := "/sandbox/vm_abc123/49990"
		require.True(t, strings.HasPrefix(r.URL.Path, prefix), "unexpected proxy path %s", r.URL.Path)
		cloned := r.Clone(r.Context())
		cloned.URL.Path = strings.TrimPrefix(r.URL.Path, prefix)
		guestSrv.ServeHTTP(w, cloned)
	}))
	defer proxySrv.Close()

	client := cubesandbox.NewClient(cubesandbox.Config{
		APIURL:     apiSrv.URL,
		ProxyURL:   proxySrv.URL,
		APIKey:     "cube-api-key",
		DaemonPort: 49990,
	})

	ctx := context.Background()
	vmID, err := client.CreateSandbox(ctx, sandbox.CreateVMRequest{TemplateID: "yuki-sandbox-base-v1", IdleTimeoutSec: 900})
	require.NoError(t, err)
	require.Equal(t, "vm_abc123", vmID)
	state, err := client.SandboxState(ctx, vmID)
	require.NoError(t, err)
	require.Equal(t, sandbox.StatusRunning, state)
	_, err = client.SandboxState(ctx, "vm_missing")
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = client.SandboxState(ctx, "vm_unavailable")
	require.Error(t, err)
	require.NotErrorIs(t, err, domain.ErrNotFound)

	target := sandbox.GuestTarget{ExternalSandboxID: vmID, AuthToken: "vm-token-xyz"}
	wr, err := client.WriteFile(ctx, target, "hello.txt", "world from cubesandbox")
	require.NoError(t, err)
	require.Equal(t, "hello.txt", wr.Path)

	sh, err := client.OpenShell(ctx, target, "", nil)
	require.NoError(t, err)
	ex, err := client.ExecShell(ctx, target, sh.SessionID, "cat hello.txt", "sync", 5000)
	require.NoError(t, err)
	require.Equal(t, "completed", ex.Status)
	require.Contains(t, ex.Output, "world from cubesandbox")

	_, err = client.RunBrowser(ctx, target, sandbox.BrowserRequest{Actions: []sandbox.BrowserAction{{Type: "navigate", URL: "https://example.org"}}})
	require.ErrorContains(t, err, "browser binary")

	_, err = client.RunBrowser(ctx, sandbox.GuestTarget{ExternalSandboxID: vmID}, sandbox.BrowserRequest{Actions: []sandbox.BrowserAction{{Type: "navigate", URL: "https://example.org"}}})
	require.ErrorContains(t, err, "status 401")

	snapID, err := client.PauseSandbox(ctx, vmID)
	require.NoError(t, err)
	require.Equal(t, "snap_99", snapID)

	resumed, err := client.ResumeSandbox(ctx, vmID, snapID, 900)
	require.NoError(t, err)
	require.Equal(t, "vm_abc123", resumed)

	require.NoError(t, client.DeleteSandbox(ctx, vmID))
}
