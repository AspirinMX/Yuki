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
	"github.com/AspirinMX/yuki/internal/core/sandbox"
)

func sandboxShellExec(command string) sandbox.ShellExecInput {
	return sandbox.ShellExecInput{Command: command}
}

func TestIntegrationE2BDesktopAgentTools(t *testing.T) {
	key := os.Getenv("E2B_API_KEY")
	if key == "" {
		t.Skip("E2B_API_KEY is not set")
	}
	client := e2b.New(e2b.Config{APIKey: key})
	repo := newFakeRepo()
	master := base64.StdEncoding.EncodeToString(make([]byte, 32))
	svc := desktop.NewService(repo, e2b.NewDesktopProvider(client), &fakeBackup{}, nil, desktop.Config{
		TemplateID: "yuki-desktop-v1", MaxRuntime: 15 * time.Minute,
		ViewerBaseURL: "https://desk.example.test", SecretKey: "integration-secret", MasterKey: master,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	userID, assistantID := uuid.New(), uuid.New()
	_, err := svc.Start(ctx, userID, assistantID)
	require.NoError(t, err)

	shell, err := svc.ExecShell(ctx, userID, assistantID, sandboxShellExec("echo agent-shell-ok"))
	require.NoError(t, err)
	require.Contains(t, shell.Output, "agent-shell-ok")

	written, err := svc.WriteFile(ctx, userID, assistantID, "/home/user/agent.txt", "file-content")
	require.NoError(t, err)
	require.NotEmpty(t, written.SHA256)
	read, err := svc.ReadFile(ctx, userID, assistantID, "/home/user/agent.txt", 0, 0)
	require.NoError(t, err)
	require.Equal(t, "file-content", read.Content)
	listed, err := svc.ListFiles(ctx, userID, assistantID, "/home/user", "*.txt")
	require.NoError(t, err)
	require.NotNil(t, listed.Entries)

	browser, err := svc.RunBrowser(ctx, userID, assistantID, sandbox.BrowserRequest{Actions: []sandbox.BrowserAction{
		{Type: "navigate", URL: "https://example.com"},
		{Type: "extract", Format: "text"},
	}})
	require.NoError(t, err)
	require.Len(t, browser.Results, 2)
	require.True(t, browser.Results[1].OK, browser.Results[1].Error)
	require.NotEmpty(t, browser.Results[1].Output)

	require.NoError(t, svc.Destroy(ctx, userID, assistantID))
}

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
	require.NotEmpty(t, viewer.RFBWSURL)
	require.NotEmpty(t, viewer.ControlWSURL)
	require.NotEmpty(t, viewer.VNCPassword)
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
