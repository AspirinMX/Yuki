package e2b_test

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/e2b"
)

func TestCreateSendsLifecycleAndNetwork(t *testing.T) {
	var got map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v2/sandboxes", r.URL.Path)
		require.Equal(t, "test-key", r.Header.Get("X-API-Key"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"sandboxID":"sbx-1","templateID":"tpl","state":"running","envdAccessToken":"envd-token","trafficAccessToken":"traffic"}`))
	}))
	defer api.Close()

	client := e2b.New(e2b.Config{APIURL: api.URL, SandboxURL: api.URL, APIKey: "test-key"})
	allowPublic, exposeLocal := false, false
	sbx, err := client.Create(context.Background(), e2b.CreateRequest{
		TemplateID: "tpl", Timeout: 15 * time.Minute, CPUCount: 2, MemoryMB: 4096,
		Metadata: map[string]string{"user_id": "u1"},
		Network: e2b.NetworkConfig{
			AllowPublicTraffic: &allowPublic, ExposeLocalhostPorts: &exposeLocal,
			EgressProxy: &e2b.EgressProxy{Address: "proxy:1080", Username: "u", Password: "p"},
		},
		AutoPause: true,
	})
	require.NoError(t, err)
	require.Equal(t, "sbx-1", sbx.ID)
	require.Equal(t, "envd-token", sbx.EnvdAccessToken)
	require.Equal(t, float64(900), got["timeout"])
	require.Equal(t, true, got["autoPause"])
	network := got["network"].(map[string]any)
	require.Equal(t, false, network["allowPublicTraffic"])
	require.Equal(t, false, network["exposeLocalhostPorts"])
	require.Equal(t, "proxy:1080", network["egressProxy"].(map[string]any)["address"])
}

func TestRunParsesConnectFrames(t *testing.T) {
	var gotBody map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/process.Process/Start", r.URL.Path)
		require.Equal(t, "sbx-1", r.Header.Get("E2b-Sandbox-Id"))
		require.Equal(t, "49983", r.Header.Get("E2b-Sandbox-Port"))
		require.Equal(t, "envd-token", r.Header.Get("X-Access-Token"))
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Len(t, raw, 5+int(binary.BigEndian.Uint32(raw[1:5])))
		require.NoError(t, json.Unmarshal(raw[5:], &gotBody))
		w.Header().Set("Content-Type", "application/connect+json")
		writeFrame(w, 0, map[string]any{"event": map[string]any{"start": map[string]any{"pid": 42}}})
		writeFrame(w, 0, map[string]any{"event": map[string]any{"data": map[string]any{"stdout": base64.StdEncoding.EncodeToString([]byte("hello"))}}})
		writeFrame(w, 0, map[string]any{"event": map[string]any{"data": map[string]any{"stderr": base64.StdEncoding.EncodeToString([]byte("warn"))}}})
		writeFrame(w, 0, map[string]any{"event": map[string]any{"end": map[string]any{"exited": true, "exit_code": 0, "status": "exit status 0"}}})
		writeFrame(w, 2, map[string]any{})
	}))
	defer api.Close()

	client := e2b.New(e2b.Config{APIURL: api.URL, SandboxURL: api.URL, APIKey: "test-key"})
	res, err := client.Run(context.Background(), "sbx-1", "envd-token", "echo hello", "/home/user", map[string]string{"A": "B"})
	require.NoError(t, err)
	require.Equal(t, 42, res.PID)
	require.Equal(t, "hello", res.Stdout)
	require.Equal(t, "warn", res.Stderr)
	require.Equal(t, 0, res.ExitCode)
	process := gotBody["process"].(map[string]any)
	require.Equal(t, "/bin/bash", process["cmd"])
	require.Equal(t, []any{"-lc", "echo hello"}, process["args"])
	require.Equal(t, "/home/user", process["cwd"])
}

func TestRunParsesConnectCamelCaseNonZeroExit(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/connect+json")
		writeFrame(w, 0, map[string]any{"event": map[string]any{"start": map[string]any{"pid": 99}}})
		writeFrame(w, 0, map[string]any{"event": map[string]any{"data": map[string]any{"stdout": base64.StdEncoding.EncodeToString([]byte("partial\n"))}}})
		writeFrame(w, 0, map[string]any{"event": map[string]any{"data": map[string]any{"stderr": base64.StdEncoding.EncodeToString([]byte("URLError: Connection refused\n"))}}})
		writeFrame(w, 0, map[string]any{"event": map[string]any{"end": map[string]any{
			"exited":   true,
			"exitCode": 1,
			"status":   "exit status 1",
			"error":    "exit status 1",
		}}})
		writeFrame(w, 2, map[string]any{})
	}))
	defer api.Close()

	client := e2b.New(e2b.Config{APIURL: api.URL, SandboxURL: api.URL, APIKey: "test-key"})
	res, err := client.Run(context.Background(), "sbx-1", "envd-token", "false", "/home/user", nil)
	require.NoError(t, err)
	require.Equal(t, 99, res.PID)
	require.Equal(t, 1, res.ExitCode)
	require.Equal(t, "exit status 1", res.Status)
	require.Equal(t, "partial\n", res.Stdout)
	require.Equal(t, "URLError: Connection refused\n", res.Stderr)
}

func TestRunPreservesOutputOnSignalError(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/connect+json")
		writeFrame(w, 0, map[string]any{"event": map[string]any{"data": map[string]any{"stderr": base64.StdEncoding.EncodeToString([]byte("killed\n"))}}})
		writeFrame(w, 0, map[string]any{"event": map[string]any{"end": map[string]any{
			"exited": false,
			"error":  "signal: terminated",
		}}})
		writeFrame(w, 2, map[string]any{})
	}))
	defer api.Close()

	client := e2b.New(e2b.Config{APIURL: api.URL, SandboxURL: api.URL, APIKey: "test-key"})
	res, err := client.Run(context.Background(), "sbx-1", "envd-token", "pkill -f self", "/home/user", nil)
	require.EqualError(t, err, "signal: terminated")
	require.Equal(t, "killed\n", res.Stderr)
	require.Equal(t, "signal: terminated", res.Status)
}

func TestFileReadWrite(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/files", r.URL.Path)
		require.Equal(t, "sbx-1", r.Header.Get("E2b-Sandbox-Id"))
		if r.Method == http.MethodGet {
			require.Equal(t, "/home/user/a.txt", r.URL.Query().Get("path"))
			_, _ = w.Write([]byte("content"))
			return
		}
		require.Equal(t, http.MethodPost, r.Method)
		body, _ := io.ReadAll(r.Body)
		require.Equal(t, "new-content", string(body))
		_, _ = w.Write([]byte(`[{"name":"a.txt"}]`))
	}))
	defer api.Close()

	client := e2b.New(e2b.Config{APIURL: api.URL, SandboxURL: api.URL, APIKey: "test-key"})
	data, err := client.ReadFile(context.Background(), "sbx-1", "envd-token", "/home/user/a.txt")
	require.NoError(t, err)
	require.Equal(t, "content", string(data))
	require.NoError(t, client.WriteFile(context.Background(), "sbx-1", "envd-token", "/home/user/a.txt", []byte("new-content")))
}

func TestAPIErrorIsTyped(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"bad key"}`))
	}))
	defer api.Close()
	client := e2b.New(e2b.Config{APIURL: api.URL, SandboxURL: api.URL, APIKey: "bad"})
	_, err := client.Get(context.Background(), "missing")
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "e2b http 401"))
}

func writeFrame(w io.Writer, flags byte, v any) {
	raw, _ := json.Marshal(v)
	header := make([]byte, 5)
	header[0] = flags
	binary.BigEndian.PutUint32(header[1:], uint32(len(raw)))
	_, _ = w.Write(header)
	_, _ = w.Write(raw)
}
