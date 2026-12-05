package sandbox_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
	"github.com/AspirinMX/yuki/pkg/id"
)

type memSandboxRepo struct {
	mu                sync.Mutex
	byAsst            map[uuid.UUID]sandbox.Instance
	leases            map[uuid.UUID]guestLease
	retired           []sandbox.Instance
	deletedAssistants map[uuid.UUID]bool
}

func newMemSandboxRepo() *memSandboxRepo {
	return &memSandboxRepo{byAsst: make(map[uuid.UUID]sandbox.Instance), leases: make(map[uuid.UUID]guestLease)}
}

type guestLease struct {
	instanceID uuid.UUID
	externalID string
	expiresAt  time.Time
}

func (r *memSandboxRepo) WithAssistantLock(_ context.Context, _ uuid.UUID, fn func(sandbox.LifecycleStore) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return fn(r)
}

func (r *memSandboxRepo) GetByAssistant(_ context.Context, userID, assistantID uuid.UUID) (sandbox.Instance, error) {
	inst, ok := r.byAsst[assistantID]
	if !ok || inst.UserID != userID {
		return sandbox.Instance{}, domain.ErrNotFound
	}
	return inst, nil
}

func (r *memSandboxRepo) RequireActiveAssistant(_ context.Context, _, assistantID uuid.UUID) error {
	if r.deletedAssistants[assistantID] {
		return domain.ErrNotFound
	}
	return nil
}

func (r *memSandboxRepo) Retire(_ context.Context, inst sandbox.Instance, _ time.Time) error {
	r.retired = append(r.retired, inst)
	delete(r.byAsst, inst.AssistantID)
	return nil
}

func (r *memSandboxRepo) Upsert(_ context.Context, inst sandbox.Instance) (sandbox.Instance, error) {
	r.byAsst[inst.AssistantID] = inst
	return inst, nil
}

func (r *memSandboxRepo) AddGuestUse(_ context.Context, instanceID uuid.UUID, externalID string, leaseID uuid.UUID, expiresAt time.Time) error {
	r.leases[leaseID] = guestLease{instanceID: instanceID, externalID: externalID, expiresAt: expiresAt}
	return nil
}

func (r *memSandboxRepo) HasGuestUse(_ context.Context, instanceID uuid.UUID, externalID string, now time.Time) (bool, error) {
	for _, lease := range r.leases {
		if lease.instanceID == instanceID && lease.externalID == externalID && lease.expiresAt.After(now) {
			return true, nil
		}
	}
	return false, nil
}

func (r *memSandboxRepo) ReleaseGuestUse(_ context.Context, leaseID uuid.UUID, externalID string, now time.Time) error {
	lease := r.leases[leaseID]
	delete(r.leases, leaseID)
	for key, inst := range r.byAsst {
		if inst.ID == lease.instanceID && inst.ExternalSandboxID == externalID {
			inst.LastActiveAt = &now
			r.byAsst[key] = inst
		}
	}
	return nil
}

func (r *memSandboxRepo) ListRunningForAVC(_ context.Context, _ int) ([]sandbox.Instance, error) {
	var out []sandbox.Instance
	for _, inst := range r.byAsst {
		if inst.Status == sandbox.StatusRunning {
			out = append(out, inst)
		}
	}
	return out, nil
}

func (r *memSandboxRepo) MarkAVCChecked(_ context.Context, _ uuid.UUID, _ string, _ time.Time) error {
	return nil
}

func (r *memSandboxRepo) ListMaintenanceCandidates(_ context.Context, now time.Time, _ int) ([]sandbox.Instance, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []sandbox.Instance
	for _, inst := range r.byAsst {
		if inst.ExternalSandboxID != "" && inst.ProviderTimeoutSec == 0 {
			out = append(out, inst)
			continue
		}
		if inst.Status == sandbox.StatusRunning && inst.LastActiveAt != nil {
			if now.Sub(*inst.LastActiveAt) >= time.Duration(inst.IdleTimeoutSec)*time.Second {
				out = append(out, inst)
			}
		}
	}
	return out, nil
}

func (r *memSandboxRepo) MarkMaintenanceChecked(_ context.Context, _ uuid.UUID, _ string, _ time.Time) error {
	return nil
}

type fakeProvider struct {
	created          int
	paused           int
	resumed          int
	deleted          int
	lastEnv          map[string]string
	missing          map[string]bool
	pauseErr         error
	pausedID         string
	disabledTimeouts int
}

func (p *fakeProvider) CreateSandbox(_ context.Context, req sandbox.CreateVMRequest) (string, error) {
	p.created++
	p.lastEnv = req.EnvVars
	return fmt.Sprintf("sbx_ext_%d", p.created), nil
}

func (p *fakeProvider) PauseSandbox(_ context.Context, externalID string) (string, error) {
	p.paused++
	if p.pauseErr == nil {
		p.pausedID = externalID
	}
	return "snap_1", p.pauseErr
}

func (p *fakeProvider) SandboxState(_ context.Context, externalID string) (string, error) {
	if p.missing[externalID] {
		return "", domain.ErrNotFound
	}
	if p.pausedID == externalID {
		return sandbox.StatusPaused, nil
	}
	return sandbox.StatusRunning, nil
}

func (p *fakeProvider) DisableSandboxTimeout(_ context.Context, externalID string) error {
	if p.missing[externalID] {
		return domain.ErrNotFound
	}
	p.disabledTimeouts++
	return nil
}

func TestEnsureRunningReplacesConfirmedMissingInstance(t *testing.T) {
	ctx := t.Context()
	provider := &fakeProvider{}
	svc := sandbox.NewService(newMemSandboxRepo(), provider, &fakeGuest{}, nil, sandbox.Config{})
	uid, aid := id.New(), id.New()
	old, _, err := svc.EnsureRunning(ctx, uid, aid)
	require.NoError(t, err)
	provider.missing = map[string]bool{old.ExternalSandboxID: true}

	replacement, target, err := svc.EnsureRunning(ctx, uid, aid)
	require.NoError(t, err)
	require.NotEqual(t, old.ExternalSandboxID, replacement.ExternalSandboxID)
	require.Equal(t, replacement.ExternalSandboxID, target.ExternalSandboxID)
	require.Equal(t, old.ID, replacement.ID)
	require.Equal(t, 2, provider.created)
}

func TestPauseIdleClearsConfirmedMissingInstance(t *testing.T) {
	ctx := t.Context()
	repo := newMemSandboxRepo()
	provider := &fakeProvider{}
	svc := sandbox.NewService(repo, provider, &fakeGuest{}, nil, sandbox.Config{})
	uid, aid := id.New(), id.New()
	inst, _, err := svc.EnsureRunning(ctx, uid, aid)
	require.NoError(t, err)
	idleSince := time.Now().Add(-time.Hour)
	inst.LastActiveAt = &idleSince
	_, err = repo.Upsert(ctx, inst)
	require.NoError(t, err)
	provider.missing = map[string]bool{inst.ExternalSandboxID: true}
	provider.pauseErr = domain.ErrNotFound

	n, err := svc.PauseIdleSandboxes(ctx, 10)
	require.NoError(t, err)
	require.Zero(t, n)
	status, err := svc.GetStatus(ctx, uid, aid)
	require.NoError(t, err)
	require.Equal(t, sandbox.StatusCold, status.Status)
	require.Empty(t, status.ExternalSandboxID)
}

func TestSweepProtectsLegacySandboxBeforeItBecomesIdle(t *testing.T) {
	ctx := t.Context()
	repo, provider := newMemSandboxRepo(), &fakeProvider{}
	svc := sandbox.NewService(repo, provider, &fakeGuest{}, nil, sandbox.Config{})
	uid, aid := id.New(), id.New()
	inst, _, err := svc.EnsureRunning(ctx, uid, aid)
	require.NoError(t, err)
	inst.ProviderTimeoutSec = 0
	_, err = repo.Upsert(ctx, inst)
	require.NoError(t, err)

	n, err := svc.PauseIdleSandboxes(ctx, 10)
	require.NoError(t, err)
	require.Zero(t, n)
	require.Equal(t, 1, provider.disabledTimeouts)
	saved, err := svc.GetStatus(ctx, uid, aid)
	require.NoError(t, err)
	require.Equal(t, -1, saved.ProviderTimeoutSec)
	require.Equal(t, sandbox.StatusRunning, saved.Status)
}

func TestParallelInitialUseCreatesOneInstance(t *testing.T) {
	ctx := t.Context()
	repo, provider := newMemSandboxRepo(), &fakeProvider{}
	first := sandbox.NewService(repo, provider, &fakeGuest{}, nil, sandbox.Config{})
	second := sandbox.NewService(repo, provider, &fakeGuest{}, nil, sandbox.Config{})
	uid, aid := id.New(), id.New()

	type result struct {
		instance sandbox.Instance
		err      error
	}
	out := make(chan result, 2)
	for _, svc := range []*sandbox.Service{first, second} {
		go func() {
			instance, _, err := svc.EnsureRunning(ctx, uid, aid)
			out <- result{instance: instance, err: err}
		}()
	}
	a, b := <-out, <-out
	require.NoError(t, a.err)
	require.NoError(t, b.err)
	require.Equal(t, a.instance.ExternalSandboxID, b.instance.ExternalSandboxID)
	require.Equal(t, 1, provider.created)
}

type blockingReadGuest struct {
	fakeGuest
	started chan struct{}
	finish  chan struct{}
}

func (g *blockingReadGuest) ReadFile(ctx context.Context, target sandbox.GuestTarget, path string, startLine, endLine, maxBytes int) (sandbox.FileReadResult, error) {
	close(g.started)
	select {
	case <-ctx.Done():
		return sandbox.FileReadResult{}, ctx.Err()
	case <-g.finish:
		return g.fakeGuest.ReadFile(ctx, target, path, startLine, endLine, maxBytes)
	}
}

func TestPauseIdleSkipsInFlightGuestUse(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	repo, provider := newMemSandboxRepo(), &fakeProvider{}
	guest := &blockingReadGuest{started: make(chan struct{}), finish: make(chan struct{})}
	svc := sandbox.NewService(repo, provider, guest, nil, sandbox.Config{})
	uid, aid := id.New(), id.New()
	readDone := make(chan error, 1)
	go func() {
		_, err := svc.ReadFile(ctx, uid, aid, "notes.txt", 0, 0)
		readDone <- err
	}()
	select {
	case <-guest.started:
	case <-ctx.Done():
		t.Fatal("guest call did not start")
	}
	require.NoError(t, repo.WithAssistantLock(ctx, aid, func(store sandbox.LifecycleStore) error {
		inst, err := store.GetByAssistant(ctx, uid, aid)
		if err != nil {
			return err
		}
		idleSince := time.Now().Add(-time.Hour)
		inst.LastActiveAt = &idleSince
		_, err = store.Upsert(ctx, inst)
		return err
	}))
	n, err := svc.PauseIdleSandboxes(ctx, 10)
	require.NoError(t, err)
	require.Zero(t, n)
	require.Zero(t, provider.paused)
	_, err = svc.Pause(ctx, uid, aid)
	require.ErrorIs(t, err, domain.ErrConflict)

	close(guest.finish)
	require.NoError(t, <-readDone)
	inst, err := svc.GetStatus(ctx, uid, aid)
	require.NoError(t, err)
	require.WithinDuration(t, time.Now(), *inst.LastActiveAt, time.Second)
}

func (p *fakeProvider) ResumeSandbox(_ context.Context, extID, _ string, _ int) (string, error) {
	p.resumed++
	p.pausedID = ""
	return extID, nil
}

func (p *fakeProvider) DeleteSandbox(_ context.Context, _ string) error {
	p.deleted++
	return nil
}

type fakeGuest struct {
	lastTarget sandbox.GuestTarget
	opened     int
	lastURL    string
}

func (g *fakeGuest) OpenShell(_ context.Context, target sandbox.GuestTarget, _ string, _ map[string]string) (sandbox.ShellOpenResult, error) {
	g.opened++
	g.lastTarget = target
	return sandbox.ShellOpenResult{SessionID: "sh_auto", Cwd: "/workspace", State: "idle"}, nil
}

func (g *fakeGuest) ExecShell(_ context.Context, target sandbox.GuestTarget, sid, cmd, mode string, _ int) (sandbox.ShellExecResult, error) {
	g.lastTarget = target
	ec := 0
	return sandbox.ShellExecResult{SessionID: sid, ExecID: "ex_1", Status: "completed", ExitCode: &ec, Cwd: "/workspace", Output: "ran: " + cmd}, nil
}

func (g *fakeGuest) PollShell(_ context.Context, _ sandbox.GuestTarget, sid string, _ int64, _, _ int) (sandbox.ShellPollResult, error) {
	return sandbox.ShellPollResult{SessionID: sid, Status: "completed", EOF: true}, nil
}

func (g *fakeGuest) InteractShell(_ context.Context, _ sandbox.GuestTarget, _, _, _ string, _ bool) error {
	return nil
}

func (g *fakeGuest) ReadFile(_ context.Context, _ sandbox.GuestTarget, path string, _, _, _ int) (sandbox.FileReadResult, error) {
	return sandbox.FileReadResult{Path: path, Content: "hello"}, nil
}

func (g *fakeGuest) ListFiles(_ context.Context, _ sandbox.GuestTarget, _, _ string, _ int) (sandbox.FileListResult, error) {
	return sandbox.FileListResult{}, nil
}

func (g *fakeGuest) WriteFile(_ context.Context, _ sandbox.GuestTarget, path, _ string) (sandbox.FileWriteResult, error) {
	return sandbox.FileWriteResult{Path: path, SHA256: "abc"}, nil
}

func (g *fakeGuest) EditFile(_ context.Context, _ sandbox.GuestTarget, path string, edits []sandbox.TextEdit, _ string) (sandbox.FileEditResult, error) {
	return sandbox.FileEditResult{Path: path, EditsApplied: len(edits)}, nil
}

func (g *fakeGuest) ImportFile(_ context.Context, _ sandbox.GuestTarget, url, targetPath, _ string, _ int64) (int64, string, string, error) {
	g.lastURL = url
	return 128, "sha_in", targetPath, nil
}

func (g *fakeGuest) ExportFile(_ context.Context, _ sandbox.GuestTarget, _, url, ct string, _ int64) (int64, string, string, error) {
	g.lastURL = url
	return 256, "sha_out", ct, nil
}

type fakeMediaPort struct {
	exportedAssetID uuid.UUID
	verified        bool
}

func (m *fakeMediaPort) PrepareSandboxImport(_ context.Context, _, _ uuid.UUID) (string, string, string, int64, error) {
	return "http://rustfs.internal:9000/presigned-get?sig=1", "sha_in", "report.csv", 128, nil
}

func (m *fakeMediaPort) PrepareSandboxExport(_ context.Context, uid uuid.UUID, filename, mimeType string) (media.Asset, string, error) {
	m.exportedAssetID = id.New()
	return media.Asset{ID: m.exportedAssetID, UserID: uid, Filename: filename, MimeType: mimeType}, "http://rustfs.internal:9000/presigned-put?sig=2", nil
}

func (m *fakeMediaPort) CompleteSandboxExport(_ context.Context, uid, assetID uuid.UUID) (media.Asset, error) {
	m.verified = true
	return media.Asset{ID: assetID, UserID: uid, Filename: "chart.png", UploadStatus: media.UploadStatusUploaded}, nil
}

func TestSandboxLifecyclePauseResumeTokenEncryptionAndPresignedTransfers(t *testing.T) {
	repo := newMemSandboxRepo()
	prov := &fakeProvider{}
	guest := &fakeGuest{}
	mp := &fakeMediaPort{}
	svc := sandbox.NewService(repo, prov, guest, mp, sandbox.Config{
		TemplateID:     "yuki-sandbox-base-v1",
		IdleTimeoutSec: 600,
		EncryptionKey:  "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	})

	ctx := context.Background()
	uid := id.New()
	aid := id.New()

	// 1. ExecShell on Cold assistant creates MicroVM with random encrypted token & auto-opens session.
	res, err := svc.ExecShell(ctx, uid, aid, sandbox.ShellExecInput{Command: "python3 -V"})
	require.NoError(t, err)
	require.Equal(t, "sh_auto", res.SessionID)
	require.Equal(t, 1, prov.created)
	require.Equal(t, 1, guest.opened)
	require.NotEmpty(t, prov.lastEnv["SANDBOX_AUTH_TOKEN"])
	require.Equal(t, prov.lastEnv["SANDBOX_AUTH_TOKEN"], guest.lastTarget.AuthToken)

	// Verify DB stored token encrypted (not plaintext).
	inst, err := svc.GetStatus(ctx, uid, aid)
	require.NoError(t, err)
	require.Equal(t, sandbox.StatusRunning, inst.Status)
	require.NotEqual(t, prov.lastEnv["SANDBOX_AUTH_TOKEN"], inst.AuthTokenEnc)

	// 2. Pause -> snapshot stored; next call Resumes seamlessly without recreating VM.
	paused, err := svc.Pause(ctx, uid, aid)
	require.NoError(t, err)
	require.Equal(t, sandbox.StatusPaused, paused.Status)
	require.Equal(t, "snap_1", paused.SnapshotID)

	_, err = svc.ReadFile(ctx, uid, aid, "main.py", 1, 20)
	require.NoError(t, err)
	require.Equal(t, 1, prov.resumed)
	require.Equal(t, 1, prov.created)

	// 3. Zero-secret RustFS Import & Export.
	imp, err := svc.ImportAssetToSandbox(ctx, uid, aid, id.New(), "data/report.csv")
	require.NoError(t, err)
	require.Equal(t, "data/report.csv", imp.Path)
	require.Contains(t, guest.lastURL, "presigned-get")

	exp, err := svc.ExportFileFromSandbox(ctx, uid, aid, "out/chart.png", "chart.png")
	require.NoError(t, err)
	require.Equal(t, mp.exportedAssetID, exp.AssetID)
	require.True(t, mp.verified)
	require.Contains(t, guest.lastURL, "presigned-put")
}

type fakeBrowserGuest struct {
	fakeGuest
	path string
}

func (g *fakeBrowserGuest) RunPlaywright(_ context.Context, target sandbox.GuestTarget, in sandbox.PlaywrightRequest) (sandbox.PlaywrightResult, error) {
	g.lastTarget = target
	result := sandbox.PlaywrightResult{Output: in.Script}
	if g.path != "" {
		result.ScreenshotPaths = []string{g.path}
	}
	return result, nil
}

func TestPlaywrightScreenshotExportsUserMedia(t *testing.T) {
	ctx := context.Background()
	uid, aid := id.New(), id.New()
	provider := &fakeProvider{}
	guest := &fakeBrowserGuest{}
	assets := &fakeMediaPort{}
	svc := sandbox.NewService(newMemSandboxRepo(), provider, guest, assets, sandbox.Config{})

	in := sandbox.PlaywrightRequest{Script: "console.log(await page.title());"}
	out, err := svc.RunPlaywright(ctx, uid, aid, in)
	require.NoError(t, err)
	require.Equal(t, in.Script, out.Output)
	require.NotEmpty(t, guest.lastTarget.AuthToken)

	guest.path = "browser-0123456789abcdef0123456789abcdef-1.png"
	out, err = svc.RunPlaywright(ctx, uid, aid, sandbox.PlaywrightRequest{Script: "await screenshot(page);"})
	require.NoError(t, err)
	require.Len(t, out.Screenshots, 1)
	require.True(t, assets.verified)
	require.Equal(t, assets.exportedAssetID, out.Screenshots[0].AssetID)
	require.Equal(t, "image/png", out.Screenshots[0].ContentType)
	require.Empty(t, out.ScreenshotPaths)
	require.Equal(t, 1, provider.created)
	require.Contains(t, guest.lastURL, "presigned-put")

	guest.path = "../not-a-browser-screenshot.png"
	assets.verified = false
	_, err = svc.RunPlaywright(ctx, uid, aid, in)
	require.ErrorContains(t, err, "invalid Playwright screenshot path")
	require.False(t, assets.verified)
}

func TestDeletedAssistantRetiresWorkspaceAndCannotStartAgain(t *testing.T) {
	ctx := t.Context()
	repo := newMemSandboxRepo()
	provider := &fakeProvider{}
	svc := sandbox.NewService(repo, provider, &fakeGuest{}, nil, sandbox.Config{})
	userID, assistantID := id.New(), id.New()
	old, _, err := svc.EnsureRunning(ctx, userID, assistantID)
	require.NoError(t, err)
	repo.deletedAssistants = map[uuid.UUID]bool{assistantID: true}
	_, _, err = svc.EnsureRunning(ctx, userID, assistantID)
	require.ErrorIs(t, err, domain.ErrNotFound)
	require.NoError(t, svc.PauseDeletedAssistantSandbox(ctx, userID, assistantID))
	require.NoError(t, svc.PauseDeletedAssistantSandbox(ctx, userID, assistantID))
	require.Equal(t, 1, provider.created)
	require.Equal(t, 1, provider.paused)
	require.Zero(t, provider.deleted)
	require.Len(t, repo.retired, 1)
	require.Equal(t, old.ID, repo.retired[0].ID)
	require.Equal(t, "snap_1", repo.retired[0].SnapshotID)
}

func TestEgressConfigEnvVars(t *testing.T) {
	require.Nil(t, (sandbox.EgressConfig{}).EnvVars())

	env := sandbox.EgressConfig{
		Socks5Addr:     "203.0.113.10",
		Socks5Port:     1081,
		Socks5Username: "user",
		Socks5Password: "pass",
		Socks5UDPAddr:  "203.0.113.11",
		Socks5UDPMode:  "udp",
		DNSMode:        "mapdns",
	}.EnvVars()
	require.Equal(t, "203.0.113.10", env["SANDBOX_EGRESS_SOCKS5_ADDR"])
	require.Equal(t, "1081", env["SANDBOX_EGRESS_SOCKS5_PORT"])
	require.Equal(t, "user", env["SANDBOX_EGRESS_SOCKS5_USERNAME"])
	require.Equal(t, "pass", env["SANDBOX_EGRESS_SOCKS5_PASSWORD"])
	require.Equal(t, "203.0.113.11", env["SANDBOX_EGRESS_SOCKS5_UDP_ADDR"])
	require.Equal(t, "udp", env["SANDBOX_EGRESS_SOCKS5_UDP_MODE"])
	require.Equal(t, "mapdns", env["SANDBOX_EGRESS_DNS_MODE"])

	minimal := sandbox.EgressConfig{Socks5Addr: "203.0.113.10"}.EnvVars()
	require.Equal(t, "1080", minimal["SANDBOX_EGRESS_SOCKS5_PORT"])
	require.Equal(t, "udp", minimal["SANDBOX_EGRESS_SOCKS5_UDP_MODE"])
	require.Equal(t, "mapdns", minimal["SANDBOX_EGRESS_DNS_MODE"])
	require.NotContains(t, minimal, "SANDBOX_EGRESS_SOCKS5_USERNAME")
	require.NotContains(t, minimal, "SANDBOX_EGRESS_SOCKS5_PASSWORD")
	require.NotContains(t, minimal, "SANDBOX_EGRESS_SOCKS5_UDP_ADDR")
}
