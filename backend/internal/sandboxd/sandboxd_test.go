package sandboxd_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/sandboxd"
)

func TestShellManagerReusableSessionSyncAutoAsyncAndSignalCleanup(t *testing.T) {
	root := t.TempDir()
	tmpDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "subproj"), 0o755))

	// Put a fake secret in parent env to verify child shells NEVER inherit SANDBOX_AUTH_TOKEN.
	t.Setenv("SANDBOX_AUTH_TOKEN", "SUPER_SECRET_TOKEN_NEVER_LEAK")

	mgr, err := sandboxd.NewShellManager(sandboxd.ShellConfig{
		WorkspaceRoot: root,
		TempDir:       tmpDir,
		ShellUID:      -1,
		ShellGID:      -1,
	})
	require.NoError(t, err)
	defer mgr.CloseAll()

	ctx := context.Background()

	// 1. Open persistent shell session.
	opened, err := mgr.Open(ctx, sandboxd.OpenShellRequest{})
	require.NoError(t, err)
	require.NotEmpty(t, opened.SessionID)

	// 2. Command 1 changes cwd & exports an env var -> must persist into Command 2!
	res1, err := mgr.Exec(ctx, opened.SessionID, sandboxd.ExecShellRequest{
		Command: "cd subproj\nexport MY_VAR='hello_yuki_sandbox'\necho step1_ok",
		Mode:    "sync",
	})
	require.NoError(t, err)
	require.Equal(t, "completed", res1.Status)
	require.NotNil(t, res1.ExitCode)
	require.Equal(t, 0, *res1.ExitCode)
	require.Contains(t, res1.Output, "step1_ok")
	require.True(t, strings.HasSuffix(res1.Cwd, "/subproj"))

	// 3. Command 2 reuses same session, verifies state persistence, multiline heredoc, and scrubbed secret.
	res2, err := mgr.Exec(ctx, opened.SessionID, sandboxd.ExecShellRequest{
		Command: `echo "var=$MY_VAR"
echo "leaked=${SANDBOX_AUTH_TOKEN:-NONE}"
cat <<'EOF'
line_a
line_b
EOF
(exit 7)`,
		Mode: "sync",
	})
	require.NoError(t, err)
	require.Equal(t, "completed", res2.Status)
	require.NotNil(t, res2.ExitCode)
	require.Equal(t, 7, *res2.ExitCode)
	require.Contains(t, res2.Output, "var=hello_yuki_sandbox")
	require.Contains(t, res2.Output, "leaked=NONE")
	require.Contains(t, res2.Output, "line_a\nline_b")

	// 4. Sync timeout auto-downgrades to async (does NOT kill command); Poll long-polls to completion.
	res3, err := mgr.Exec(ctx, opened.SessionID, sandboxd.ExecShellRequest{
		Command:   "echo started_slow; sleep 0.4; echo finished_slow",
		Mode:      "sync",
		TimeoutMS: 120,
	})
	require.NoError(t, err)
	require.Equal(t, "running", res3.Status)

	var combined strings.Builder
	combined.WriteString(res3.Output)
	offset := res3.NextOffset
	var finalPoll sandboxd.PollShellResponse
	for range 10 {
		p, err := mgr.Poll(ctx, opened.SessionID, sandboxd.PollShellRequest{
			Offset: offset,
			WaitMS: 500,
		})
		require.NoError(t, err)
		combined.WriteString(p.Output)
		offset = p.NextOffset
		finalPoll = p
		if p.Status == "completed" {
			break
		}
	}
	require.Equal(t, "completed", finalPoll.Status)
	require.NotNil(t, finalPoll.ExitCode)
	require.Equal(t, 0, *finalPoll.ExitCode)
	require.Contains(t, combined.String(), "started_slow")
	require.Contains(t, combined.String(), "finished_slow")

	// 5. Async long-running command cleanly stopped via close.
	res4, err := mgr.Exec(ctx, opened.SessionID, sandboxd.ExecShellRequest{
		Command: "sleep 30",
		Mode:    "async",
	})
	require.NoError(t, err)
	require.Equal(t, "running", res4.Status)
	require.NoError(t, mgr.Interact(ctx, opened.SessionID, sandboxd.InteractShellRequest{
		Signal: "SIGKILL",
		Close:  true,
	}))
}

func TestFileManagerSafetyEditsAndPresignedRustFSTransfers(t *testing.T) {
	root := t.TempDir()
	fm := sandboxd.NewFileManager(root)

	// 1. Write + Read with line range + Edit with optimistic SHA-256 lock.
	wr, err := fm.WriteFile(sandboxd.WriteFileRequest{
		Path:    "src/app.py",
		Content: "line1\nvalue = 10\nline3\n",
	})
	require.NoError(t, err)
	require.Equal(t, "src/app.py", wr.Path)
	require.NotEmpty(t, wr.SHA256)

	rd, err := fm.ReadFile(sandboxd.ReadFileRequest{
		Path:      "src/app.py",
		StartLine: 2,
		EndLine:   2,
	})
	require.NoError(t, err)
	require.Equal(t, "value = 10", rd.Content)
	require.Equal(t, wr.SHA256, rd.SHA256)

	// Wrong expected_sha256 rejected.
	_, err = fm.EditFile(sandboxd.EditFileRequest{
		Path:           "src/app.py",
		ExpectedSHA256: "deadbeef",
		Edits:          []sandboxd.TextEdit{{OldText: "value = 10", NewText: "value = 20"}},
	})
	require.Error(t, err)

	// Valid edit succeeds atomically.
	ed, err := fm.EditFile(sandboxd.EditFileRequest{
		Path:           "src/app.py",
		ExpectedSHA256: rd.SHA256,
		Edits:          []sandboxd.TextEdit{{OldText: "value = 10", NewText: "value = 42"}},
	})
	require.NoError(t, err)
	require.Equal(t, 1, ed.EditsApplied)
	require.NotEqual(t, rd.SHA256, ed.SHA256)

	// 2. Path traversal and symlink escape MUST be blocked!
	_, err = fm.ReadFile(sandboxd.ReadFileRequest{Path: "../../etc/passwd"})
	require.Error(t, err)

	outside := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("nope"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "escape_link")))
	_, err = fm.ReadFile(sandboxd.ReadFileRequest{Path: "escape_link/secret.txt"})
	require.Error(t, err)

	// 3. Presigned RustFS Import & Export (zero permanent credentials inside sandbox).
	var uploaded []byte
	var uploadedCT string
	fakeRustFS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("csv,header\n1,hello\n"))
		case http.MethodPut:
			uploadedCT = r.Header.Get("Content-Type")
			uploaded, _ = io.ReadAll(r.Body)
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer fakeRustFS.Close()

	imp, err := fm.ImportFile(context.Background(), sandboxd.ImportFileRequest{
		DownloadURL: fakeRustFS.URL + "/presigned-get",
		TargetPath:  "data/input.csv",
	})
	require.NoError(t, err)
	require.Equal(t, int64(len("csv,header\n1,hello\n")), imp.SizeBytes)
	importedInfo, err := os.Stat(filepath.Join(root, "data", "input.csv"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o644), importedInfo.Mode().Perm())

	exp, err := fm.ExportFile(context.Background(), sandboxd.ExportFileRequest{
		SourcePath:  "src/app.py",
		UploadURL:   fakeRustFS.URL + "/presigned-put",
		ContentType: "text/x-python",
	})
	require.NoError(t, err)
	require.Equal(t, "text/x-python", uploadedCT)
	require.Equal(t, "line1\nvalue = 42\nline3\n", string(uploaded))
	require.Equal(t, ed.SHA256, exp.SHA256)
}

func TestSandboxdHTTPAuthEnforcement(t *testing.T) {
	root := t.TempDir()
	mgr, err := sandboxd.NewShellManager(sandboxd.ShellConfig{WorkspaceRoot: root, TempDir: t.TempDir(), ShellUID: -1, ShellGID: -1})
	require.NoError(t, err)
	defer mgr.CloseAll()

	srv := sandboxd.NewServer("tok-secret-123", mgr, sandboxd.NewFileManager(root))
	ts := httptest.NewServer(srv)
	defer ts.Close()

	// Unauthenticated request rejected with 401.
	resp, err := http.Post(ts.URL+"/v1/files/list", "application/json", bytes.NewReader([]byte(`{}`)))
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode)

	// Authenticated request succeeds.
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/files/list", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Authorization", "Bearer tok-secret-123")
	resp2, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp2.Body.Close()
	require.Equal(t, http.StatusOK, resp2.StatusCode)
	var listResp sandboxd.ListFilesResponse
	require.NoError(t, json.NewDecoder(resp2.Body).Decode(&listResp))
}

func TestFileExportRejectsNonRegularFiles(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, syscall.Mkfifo(filepath.Join(root, "named-pipe"), 0o600))
	manager := sandboxd.NewFileManager(root)
	_, err := manager.ExportFile(context.Background(), sandboxd.ExportFileRequest{
		SourcePath: "named-pipe", UploadURL: "http://example.invalid",
	})
	require.ErrorContains(t, err, "regular files")
}

func TestBrowserRequiresGuestTokenAndNetworkPolicy(t *testing.T) {
	root := t.TempDir()
	shells, err := sandboxd.NewShellManager(sandboxd.ShellConfig{
		WorkspaceRoot: root,
		TempDir:       filepath.Join(root, "tmp"),
		ShellUID:      os.Geteuid() + 1,
		ShellGID:      1000,
	})
	require.NoError(t, err)
	manager := sandboxd.NewBrowserManager(shells, "/not-used/obscura", filepath.Join(root, "network-ready"), os.Geteuid()+1, 1000)
	handler := sandboxd.NewServer("browser-token", shells, sandboxd.NewFileManager(root)).WithBrowser(manager)

	call := func(token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/browser", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	valid := `{"actions":[{"type":"navigate","url":"https://example.org"}]}`
	require.Equal(t, http.StatusUnauthorized, call("wrong-token", valid).Code)
	require.Equal(t, http.StatusBadRequest, call("browser-token", valid+`{}`).Code)
	blocked := call("browser-token", valid)
	require.Equal(t, http.StatusBadRequest, blocked.Code)
	require.Contains(t, blocked.Body.String(), "network policy is not ready")
}
