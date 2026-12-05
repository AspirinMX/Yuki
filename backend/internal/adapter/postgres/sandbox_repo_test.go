package postgres_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/cubesandbox"
	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
)

func sandboxTestDB(t *testing.T) (*postgres.DB, uuid.UUID, uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("YUKI_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("YUKI_TEST_POSTGRES_URL must point to a disposable migrated database")
	}
	ctx := t.Context()
	db, err := postgres.Open(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(db.Close)
	uid, aid := uuid.New(), uuid.New()
	_, err = db.Pool.Exec(ctx, `INSERT INTO users (id, email, username, password_hash) VALUES ($1, $2, $3, 'test')`,
		uid, uid.String()+"@example.test", uid.String())
	require.NoError(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := db.Pool.Exec(ctx, `DELETE FROM audit_outbox_events WHERE routing_key = $1`, uid.String())
		require.NoError(t, err)
		_, err = db.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
		require.NoError(t, err)
	})
	_, err = db.Pool.Exec(ctx, `INSERT INTO assistants (id, user_id, name, system_prompt) VALUES ($1, $2, 'test sandbox', '')`, aid, uid)
	require.NoError(t, err)
	return db, uid, aid
}

func TestSandboxRepositoryGuestUseAndAVCDeduplication(t *testing.T) {
	db, uid, aid := sandboxTestDB(t)
	ctx := t.Context()
	repo := postgres.NewSandboxRepository(db)
	now := time.Now().UTC().Truncate(time.Microsecond)
	idleSince := now.Add(-time.Hour)
	leaseID := uuid.New()
	inst := sandbox.Instance{
		ID: uuid.New(), UserID: uid, AssistantID: aid, ExternalSandboxID: "vm-" + aid.String(),
		Status: sandbox.StatusRunning, Provider: sandbox.ProviderCubeSandbox,
		IdleTimeoutSec: 3, ProviderTimeoutSec: 903, LastActiveAt: &idleSince, CreatedAt: idleSince, UpdatedAt: idleSince,
	}
	require.NoError(t, repo.WithAssistantLock(ctx, aid, func(store sandbox.LifecycleStore) error {
		if _, err := store.Upsert(ctx, inst); err != nil {
			return err
		}
		return store.AddGuestUse(ctx, inst.ID, inst.ExternalSandboxID, leaseID, now.Add(time.Minute))
	}))
	require.NoError(t, repo.WithAssistantLock(ctx, aid, func(store sandbox.LifecycleStore) error {
		active, err := store.HasGuestUse(ctx, inst.ID, inst.ExternalSandboxID, now)
		require.True(t, active)
		return err
	}))
	found, err := repo.ListMaintenanceCandidates(ctx, now, 50)
	require.NoError(t, err)
	for _, row := range found {
		require.NotEqual(t, inst.ID, row.ID)
	}

	require.NoError(t, repo.WithAssistantLock(ctx, aid, func(store sandbox.LifecycleStore) error {
		return store.ReleaseGuestUse(ctx, leaseID, inst.ExternalSandboxID, now)
	}))
	found, err = repo.ListMaintenanceCandidates(ctx, now.Add(3*time.Second), 50)
	require.NoError(t, err)
	saved, err := repo.GetByAssistant(ctx, uid, aid)
	require.NoError(t, err)
	require.True(t, saved.LastActiveAt.Equal(now))
	require.Contains(t, found, saved)
	require.NoError(t, repo.MarkAVCChecked(ctx, inst.ID, inst.ExternalSandboxID, now))

	auditor := audit.NewService(postgres.NewAuditRepository(db), nil, "")
	const line = `type=AVC msg=audit(1733100001.222:99): avc: denied { read } scontext=system_u:system_r:yuki_workspace_t:s0 tclass=file permissive=0`
	for range 2 {
		_, matched, err := auditor.RecordSELinuxAVC(ctx, uid.String(), aid.String(), inst.ExternalSandboxID, line)
		require.True(t, matched)
		require.NoError(t, err)
	}
	var count int
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_outbox_events WHERE routing_key = $1`, uid.String()).Scan(&count))
	require.Equal(t, 1, count)
}

func TestSandboxLifecycleWithCubeSandbox(t *testing.T) {
	apiURL, proxyURL, keyFile, template := os.Getenv("YUKI_TEST_CUBE_API"), os.Getenv("YUKI_TEST_CUBE_PROXY"),
		os.Getenv("YUKI_TEST_CUBE_KEY_FILE"), os.Getenv("YUKI_TEST_CUBE_TEMPLATE")
	if apiURL == "" || proxyURL == "" || keyFile == "" || template == "" {
		t.Skip("set YUKI_TEST_CUBE_API, YUKI_TEST_CUBE_PROXY, YUKI_TEST_CUBE_KEY_FILE and YUKI_TEST_CUBE_TEMPLATE for a test cluster")
	}
	key, err := os.ReadFile(keyFile)
	require.NoError(t, err)
	db, uid, aid := sandboxTestDB(t)
	ctx := t.Context()
	repo := postgres.NewSandboxRepository(db)
	client := cubesandbox.NewClient(cubesandbox.Config{APIURL: apiURL, ProxyURL: proxyURL, APIKey: strings.TrimSpace(string(key))})
	svc := sandbox.NewService(repo, client, client, nil, sandbox.Config{TemplateID: template})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, err := svc.Reset(ctx, uid, aid)
		require.NoError(t, err)
	})

	original, _, err := svc.EnsureRunning(ctx, uid, aid)
	require.NoError(t, err)
	_, err = svc.WriteFile(ctx, uid, aid, "lifecycle-test.txt", "snapshot preserved")
	require.NoError(t, err)
	_, err = db.Pool.Exec(ctx, `UPDATE assistant_sandboxes SET last_active_at = now() - interval '1 hour' WHERE id = $1`, original.ID)
	require.NoError(t, err)
	paused, err := svc.PauseIdleSandboxes(ctx, 25)
	require.NoError(t, err)
	require.Equal(t, 1, paused)
	state, err := client.SandboxState(ctx, original.ExternalSandboxID)
	require.NoError(t, err)
	require.Equal(t, sandbox.StatusPaused, state)
	file, err := svc.ReadFile(ctx, uid, aid, "lifecycle-test.txt", 0, 0)
	require.NoError(t, err)
	require.Contains(t, file.Content, "snapshot preserved")

	current, err := svc.GetStatus(ctx, uid, aid)
	require.NoError(t, err)
	require.NoError(t, client.DeleteSandbox(ctx, current.ExternalSandboxID))
	replacement, target, err := svc.EnsureRunning(ctx, uid, aid)
	require.NoError(t, err)
	require.NotEqual(t, current.ExternalSandboxID, replacement.ExternalSandboxID)
	_, err = client.ListAVCDenials(ctx, target)
	require.NoError(t, err)
	guestPolicy, err := svc.ExecShell(ctx, uid, aid, sandbox.ShellExecInput{
		Command:   "if test -r /sys/fs/selinux/enforce; then cat /sys/fs/selinux/enforce; else echo unavailable; fi",
		Mode:      "sync",
		TimeoutMS: 5000,
	})
	require.NoError(t, err)
	t.Logf("guest /sys/fs/selinux/enforce: %q", strings.TrimSpace(guestPolicy.Output))
}
