//go:build integration

package e2b_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/e2b"
)

func TestIntegrationLifecycleCommandAndFiles(t *testing.T) {
	key := os.Getenv("E2B_API_KEY")
	if key == "" {
		t.Skip("E2B_API_KEY is not set")
	}
	client := e2b.New(e2b.Config{APIKey: key})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	allowPublic, exposeLocal := false, false
	sbx, err := client.Create(ctx, e2b.CreateRequest{
		TemplateID: "yuki-desktop-v1", Timeout: 2 * time.Minute,
		CPUCount: 2, MemoryMB: 4096,
		Network:   e2b.NetworkConfig{AllowPublicTraffic: &allowPublic, ExposeLocalhostPorts: &exposeLocal},
		AutoPause: true,
		Metadata:  map[string]string{"purpose": "yuki-e2b-adapter-integration"},
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		_ = client.Kill(cleanup, sbx.ID)
	})
	require.NotEmpty(t, sbx.EnvdAccessToken)

	res, err := client.Run(ctx, sbx.ID, sbx.EnvdAccessToken, "echo adapter-ok; id -u", "/home/user", nil)
	require.NoError(t, err)
	require.Equal(t, 0, res.ExitCode)
	require.Contains(t, res.Stdout, "adapter-ok")

	require.NoError(t, client.WriteFile(ctx, sbx.ID, sbx.EnvdAccessToken, "/home/user/adapter.txt", []byte("file-ok")))
	data, err := client.ReadFile(ctx, sbx.ID, sbx.EnvdAccessToken, "/home/user/adapter.txt")
	require.NoError(t, err)
	require.Equal(t, "file-ok", string(data))

	require.NoError(t, client.Pause(ctx, sbx.ID))
	paused, err := client.Get(ctx, sbx.ID)
	require.NoError(t, err)
	require.Equal(t, "paused", paused.State)

	resumed, err := client.Connect(ctx, sbx.ID, 2*time.Minute)
	require.NoError(t, err)
	require.NotEmpty(t, resumed.EnvdAccessToken)
	res2, err := client.Run(ctx, sbx.ID, resumed.EnvdAccessToken, "cat /home/user/adapter.txt", "/home/user", nil)
	require.NoError(t, err)
	require.Equal(t, "file-ok", res2.Stdout)
}
