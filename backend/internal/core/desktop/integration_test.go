//go:build integration

package desktop_test

import (
	"context"
	"encoding/base64"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/e2b"
	"github.com/AspirinMX/yuki/internal/core/desktop"
)

func TestIntegrationE2BDesktopLifecycle(t *testing.T) {
	key := os.Getenv("E2B_API_KEY")
	if key == "" {
		t.Skip("E2B_API_KEY is not set")
	}
	client := e2b.New(e2b.Config{APIKey: key})
	repo := newFakeRepo()
	backup := &fakeBackup{}
	master := base64.StdEncoding.EncodeToString(make([]byte, 32))
	svc := desktop.NewService(repo, e2b.NewDesktopProvider(client), backup, nil, desktop.Config{
		TemplateID: "yuki-desktop-v1", MaxRuntime: 15 * time.Minute,
		ViewerBaseURL: "https://desk.example.test", SecretKey: "integration-secret", MasterKey: master,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	userID, assistantID := uuid.New(), uuid.New()

	viewer, err := svc.Start(ctx, userID, assistantID)
	require.NoError(t, err)
	require.NotEmpty(t, viewer.URL)
	inst, err := svc.GetStatus(ctx, userID, assistantID)
	require.NoError(t, err)
	require.Equal(t, desktop.StatusRunning, inst.Status)
	require.NotEmpty(t, inst.ExternalID)

	paused, err := svc.Pause(ctx, userID, assistantID)
	require.NoError(t, err)
	require.Equal(t, desktop.StatusPaused, paused.Status)
	require.Equal(t, 1, backup.backups)

	require.NoError(t, svc.Destroy(ctx, userID, assistantID))
	destroyed, err := svc.GetStatus(ctx, userID, assistantID)
	require.NoError(t, err)
	require.Equal(t, desktop.StatusDestroyed, destroyed.Status)
}
