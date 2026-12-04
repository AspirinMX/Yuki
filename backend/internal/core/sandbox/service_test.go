package sandbox_test

import (
	"context"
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
	byAsst map[uuid.UUID]sandbox.Instance
}

func newMemSandboxRepo() *memSandboxRepo {
	return &memSandboxRepo{byAsst: make(map[uuid.UUID]sandbox.Instance)}
}

func (r *memSandboxRepo) GetByAssistant(_ context.Context, userID, assistantID uuid.UUID) (sandbox.Instance, error) {
	inst, ok := r.byAsst[assistantID]
	if !ok || inst.UserID != userID {
		return sandbox.Instance{}, domain.ErrNotFound
	}
	return inst, nil
}

func (r *memSandboxRepo) Upsert(_ context.Context, inst sandbox.Instance) (sandbox.Instance, error) {
	r.byAsst[inst.AssistantID] = inst
	return inst, nil
}

func (r *memSandboxRepo) TouchActivity(_ context.Context, _ uuid.UUID, _ time.Time) error {
	return nil
}

func (r *memSandboxRepo) ListIdleRunning(_ context.Context, now time.Time, _ int) ([]sandbox.Instance, error) {
	var out []sandbox.Instance
	for _, inst := range r.byAsst {
		if inst.Status == sandbox.StatusRunning && inst.LastActiveAt != nil {
			if now.Sub(*inst.LastActiveAt) >= time.Duration(inst.IdleTimeoutSec)*time.Second {
				out = append(out, inst)
			}
		}
	}
	return out, nil
}

type fakeProvider struct {
	created int
	paused  int
	resumed int
	deleted int
	lastEnv map[string]string
}

func (p *fakeProvider) CreateSandbox(_ context.Context, req sandbox.CreateVMRequest) (string, error) {
	p.created++
	p.lastEnv = req.EnvVars
	return "sbx_ext_1", nil
}

func (p *fakeProvider) PauseSandbox(_ context.Context, _ string) (string, error) {
	p.paused++
	return "snap_1", nil
}

func (p *fakeProvider) ResumeSandbox(_ context.Context, extID, _ string, _ int) (string, error) {
	p.resumed++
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

func (m *fakeMediaPort) CompletePresignedUpload(_ context.Context, uid, assetID uuid.UUID) (media.Asset, error) {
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
