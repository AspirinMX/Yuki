package desktop_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/desktop"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
)

type fakeRepo struct {
	byAssistant map[uuid.UUID]desktop.Sandbox
	tickets     map[string]desktop.ViewerTicket
	keys        map[uuid.UUID]desktop.DataKey
	backups     []desktop.Backup
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{byAssistant: map[uuid.UUID]desktop.Sandbox{}, tickets: map[string]desktop.ViewerTicket{}, keys: map[uuid.UUID]desktop.DataKey{}}
}

func (r *fakeRepo) WithAssistantLock(_ context.Context, _ uuid.UUID, fn func(desktop.Store) error) error {
	return fn((*fakeStore)(r))
}

func (r *fakeRepo) GetByAssistant(_ context.Context, userID, assistantID uuid.UUID) (desktop.Sandbox, error) {
	s, ok := r.byAssistant[assistantID]
	if !ok || s.UserID != userID {
		return desktop.Sandbox{}, domain.ErrNotFound
	}
	return s, nil
}

func (r *fakeRepo) GetByID(_ context.Context, id uuid.UUID) (desktop.Sandbox, error) {
	for _, s := range r.byAssistant {
		if s.ID == id {
			return s, nil
		}
	}
	return desktop.Sandbox{}, domain.ErrNotFound
}

func (r *fakeRepo) ResolveViewerTicket(_ context.Context, hash string, now time.Time) (desktop.Sandbox, desktop.ViewerTicket, error) {
	t, ok := r.tickets[hash]
	if !ok || t.ExpiresAt.Before(now) {
		return desktop.Sandbox{}, desktop.ViewerTicket{}, domain.ErrNotFound
	}
	for _, s := range r.byAssistant {
		if s.ID == t.SandboxID {
			return s, t, nil
		}
	}
	return desktop.Sandbox{}, desktop.ViewerTicket{}, domain.ErrNotFound
}

func (r *fakeRepo) AdminList(_ context.Context, _, _ int) ([]desktop.AdminSandbox, int, error) {
	return nil, 0, nil
}

func (r *fakeRepo) RevokeViewerTickets(_ context.Context, sandboxID uuid.UUID, _ time.Time) error {
	for k, t := range r.tickets {
		if t.SandboxID == sandboxID {
			delete(r.tickets, k)
		}
	}
	return nil
}

type fakeStore fakeRepo

func (s *fakeStore) GetByAssistant(ctx context.Context, userID, assistantID uuid.UUID) (desktop.Sandbox, error) {
	return (*fakeRepo)(s).GetByAssistant(ctx, userID, assistantID)
}
func (s *fakeStore) GetByID(ctx context.Context, id uuid.UUID) (desktop.Sandbox, error) {
	return (*fakeRepo)(s).GetByID(ctx, id)
}
func (s *fakeStore) Upsert(_ context.Context, in desktop.Sandbox) (desktop.Sandbox, error) {
	if in.ID == uuid.Nil {
		in.ID = uuid.New()
	}
	if in.CreatedAt.IsZero() {
		in.CreatedAt = time.Now().UTC()
	}
	in.UpdatedAt = time.Now().UTC()
	s.byAssistant[in.AssistantID] = in
	return in, nil
}
func (s *fakeStore) RevokeViewerTickets(ctx context.Context, sandboxID uuid.UUID, now time.Time) error {
	return (*fakeRepo)(s).RevokeViewerTickets(ctx, sandboxID, now)
}
func (s *fakeStore) CreateViewerTicket(_ context.Context, in desktop.ViewerTicket) error {
	s.tickets[in.TokenHash] = in
	return nil
}
func (s *fakeStore) GetDataKey(ctx context.Context, userID uuid.UUID) (desktop.DataKey, error) {
	if k, ok := s.keys[userID]; ok {
		return k, nil
	}
	return desktop.DataKey{}, domain.ErrNotFound
}
func (s *fakeStore) PutDataKey(_ context.Context, in desktop.DataKey) error {
	if _, ok := s.keys[in.UserID]; !ok {
		s.keys[in.UserID] = in
	}
	return nil
}
func (s *fakeStore) CreateBackup(_ context.Context, in desktop.Backup) error {
	s.backups = append(s.backups, in)
	return nil
}
func (s *fakeStore) LatestBackup(_ context.Context, sandboxID uuid.UUID) (desktop.Backup, error) {
	for i := len(s.backups) - 1; i >= 0; i-- {
		if s.backups[i].SandboxID == sandboxID {
			return s.backups[i], nil
		}
	}
	return desktop.Backup{}, domain.ErrNotFound
}

type fakeProvider struct {
	state        string
	envdToken    string
	traffic      string
	created      int
	initRuns     int
	killed       bool
	lastCommand  string
	writtenPaths []string
	writtenFiles map[string][]byte
	openFiles    map[string][]byte
	runFn        func(command string) (desktop.CommandResult, error)
}

func (p *fakeProvider) Create(_ context.Context, _ desktop.CreateSpec) (desktop.ProviderSandbox, error) {
	p.created++
	p.state = desktop.StatusRunning
	return desktop.ProviderSandbox{ID: "sbx-1", State: p.state, EnvdToken: "envd-token", TrafficToken: "traffic-token"}, nil
}
func (p *fakeProvider) Get(_ context.Context, _ string) (desktop.ProviderSandbox, error) {
	return desktop.ProviderSandbox{ID: "sbx-1", State: p.state, EnvdToken: "envd-token", TrafficToken: "traffic-token"}, nil
}
func (p *fakeProvider) Connect(_ context.Context, _ string, _ time.Duration) (desktop.ProviderSandbox, error) {
	p.state = desktop.StatusRunning
	return desktop.ProviderSandbox{ID: "sbx-1", State: p.state, EnvdToken: "envd-token", TrafficToken: "traffic-token"}, nil
}
func (p *fakeProvider) Pause(_ context.Context, _ string) error {
	p.state = desktop.StatusPaused
	return nil
}
func (p *fakeProvider) Kill(_ context.Context, _ string) error {
	p.killed = true
	p.state = "killed"
	return nil
}
func (p *fakeProvider) SetTimeout(context.Context, string, time.Duration) error { return nil }
func (p *fakeProvider) Run(_ context.Context, _, _, command, _ string, _ map[string]string) (desktop.CommandResult, error) {
	p.lastCommand = command
	if strings.Contains(command, "init-desktop") {
		p.initRuns++
	}
	if p.runFn != nil {
		return p.runFn(command)
	}
	return desktop.CommandResult{ExitCode: 0, Stdout: "ok"}, nil
}
func (p *fakeProvider) OpenFile(_ context.Context, _, _, filePath string) (io.ReadCloser, error) {
	if data, ok := p.openFiles[filePath]; ok {
		return io.NopCloser(bytes.NewReader(data)), nil
	}
	return io.NopCloser(strings.NewReader("tar")), nil
}
func (p *fakeProvider) WriteFile(_ context.Context, _, _, filePath string, r io.Reader) error {
	p.writtenPaths = append(p.writtenPaths, filePath)
	if p.writtenFiles == nil {
		p.writtenFiles = map[string][]byte{}
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	p.writtenFiles[filePath] = raw
	return nil
}
func (p *fakeProvider) GetHost(string, int) string { return "6080-sbx-1.e2b.app" }

type fakeBackup struct {
	backups  int
	verified int
}

func (b *fakeBackup) Backup(context.Context, uuid.UUID, string, io.Reader) (desktop.BackupResult, error) {
	b.backups++
	return desktop.BackupResult{SnapshotID: "snap-1", SizeBytes: 3}, nil
}
func (b *fakeBackup) Restore(context.Context, uuid.UUID, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("tar")), nil
}
func (b *fakeBackup) Verify(context.Context, uuid.UUID, string, string) error {
	b.verified++
	return nil
}

func newTestService(repo desktop.Repository, provider desktop.Provider, backup desktop.BackupManager) *desktop.Service {
	master := base64.StdEncoding.EncodeToString(make([]byte, 32))
	return desktop.NewService(repo, provider, backup, nil, desktop.Config{
		TemplateID: "yuki-desktop-v1", MaxRuntime: 15 * time.Minute,
		ViewerBaseURL: "https://desk.example.test", SecretKey: "test-secret",
		MasterKey: master,
	})
}

func TestDesktopCreateStartPauseResumeDestroy(t *testing.T) {
	repo := newFakeRepo()
	provider := &fakeProvider{state: desktop.StatusRunning}
	backup := &fakeBackup{}
	svc := newTestService(repo, provider, backup)
	ctx := context.Background()
	userID, assistantID := uuid.New(), uuid.New()

	viewer, err := svc.Start(ctx, userID, assistantID)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(viewer.RFBWSURL, "wss://desk.example.test/api/v1/desktop/"))
	require.True(t, strings.HasSuffix(viewer.RFBWSURL, "/ws/rfb"))
	require.True(t, strings.HasSuffix(viewer.ControlWSURL, "/ws/control"))
	require.NotEmpty(t, viewer.VNCPassword)
	require.NotContains(t, viewer.RFBWSURL, viewer.VNCPassword)
	require.Greater(t, viewer.RuntimeRemainingSec, 0)
	require.Equal(t, 1, provider.created)
	require.Equal(t, 1, provider.initRuns)

	u, err := url.Parse(viewer.RFBWSURL)
	require.NoError(t, err)
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	require.GreaterOrEqual(t, len(parts), 4)
	token := parts[3]
	target, err := svc.ResolveViewer(ctx, token)
	require.NoError(t, err)
	require.Equal(t, "sbx-1", target.ExternalID)
	require.Equal(t, "traffic-token", target.TrafficToken)
	require.Equal(t, "6080-sbx-1.e2b.app", svc.Host("sbx-1", 6080))

	paused, err := svc.Pause(ctx, userID, assistantID)
	require.NoError(t, err)
	require.Equal(t, desktop.StatusPaused, paused.Status)
	require.Equal(t, 1, backup.backups)
	require.Equal(t, 1, backup.verified)
	require.Equal(t, desktop.StatusPaused, provider.state)

	running, err := svc.EnsureRunning(ctx, userID, assistantID)
	require.NoError(t, err)
	require.Equal(t, desktop.StatusRunning, running.Status)
	require.Equal(t, 2, provider.initRuns)

	require.NoError(t, svc.Destroy(ctx, userID, assistantID))
	require.True(t, provider.killed)
	require.Equal(t, 2, backup.backups)
	require.Equal(t, desktop.StatusDestroyed, repo.byAssistant[assistantID].Status)
}

func TestDesktopAutoPauseIsReconciled(t *testing.T) {
	repo := newFakeRepo()
	provider := &fakeProvider{state: desktop.StatusRunning}
	svc := newTestService(repo, provider, &fakeBackup{})
	ctx := context.Background()
	userID, assistantID := uuid.New(), uuid.New()
	_, err := svc.Start(ctx, userID, assistantID)
	require.NoError(t, err)

	provider.state = desktop.StatusPaused
	status, err := svc.GetStatus(ctx, userID, assistantID)
	require.NoError(t, err)
	require.Equal(t, desktop.StatusPaused, status.Status)
}

func TestDesktopMissingIsCold(t *testing.T) {
	svc := newTestService(newFakeRepo(), &fakeProvider{state: desktop.StatusRunning}, &fakeBackup{})
	status, err := svc.GetStatus(context.Background(), uuid.New(), uuid.New())
	require.NoError(t, err)
	require.Equal(t, desktop.StatusCold, status.Status)
}

type fakeMediaRepo struct {
	assets map[uuid.UUID]media.Asset
}

func (r *fakeMediaRepo) CreateAsset(_ context.Context, asset media.Asset) (media.Asset, error) {
	if r.assets == nil {
		r.assets = map[uuid.UUID]media.Asset{}
	}
	r.assets[asset.ID] = asset
	return asset, nil
}
func (r *fakeMediaRepo) GetAsset(_ context.Context, userID, assetID uuid.UUID) (media.Asset, error) {
	a, ok := r.assets[assetID]
	if !ok || a.UserID != userID {
		return media.Asset{}, domain.ErrNotFound
	}
	return a, nil
}
func (r *fakeMediaRepo) MarkUploaded(_ context.Context, _, assetID uuid.UUID, sizeBytes int64, thumbKey string, meta media.AssetMeta) (media.Asset, error) {
	a := r.assets[assetID]
	a.SizeBytes = sizeBytes
	a.ThumbnailKey = thumbKey
	a.Meta = meta
	a.UploadStatus = media.UploadStatusUploaded
	r.assets[assetID] = a
	return a, nil
}
func (r *fakeMediaRepo) MarkUploadFailed(context.Context, uuid.UUID, uuid.UUID) error { return nil }
func (r *fakeMediaRepo) WithAssetLock(_ context.Context, userID, assetID uuid.UUID, fn func(media.Repository, media.Asset) error) error {
	a, err := r.GetAsset(context.Background(), userID, assetID)
	if err != nil {
		return err
	}
	return fn(r, a)
}
func (r *fakeMediaRepo) ListExpiredUploads(context.Context, time.Time, int) ([]media.Asset, error) {
	return nil, nil
}

type fakeObjectStore struct {
	objects map[string][]byte
	types   map[string]string
}

func (s *fakeObjectStore) Bucket() string { return "yuki-test" }
func (s *fakeObjectStore) PutObject(_ context.Context, key, contentType string, data []byte) error {
	if s.objects == nil {
		s.objects = map[string][]byte{}
		s.types = map[string]string{}
	}
	s.objects[key] = append([]byte(nil), data...)
	s.types[key] = contentType
	return nil
}
func (s *fakeObjectStore) HeadObject(_ context.Context, key string) (int64, string, error) {
	data, ok := s.objects[key]
	if !ok {
		return 0, "", domain.ErrNotFound
	}
	return int64(len(data)), s.types[key], nil
}
func (s *fakeObjectStore) OpenObject(_ context.Context, key string) (io.ReadCloser, error) {
	data, ok := s.objects[key]
	if !ok {
		return nil, domain.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}
func (s *fakeObjectStore) PresignPut(context.Context, string, string, time.Duration) (string, error) {
	return "", errors.New("presigned PUT should not be used for sandbox export")
}
func (s *fakeObjectStore) PresignGet(context.Context, string, time.Duration) (string, error) {
	return "http://example.test/get", nil
}
func (s *fakeObjectStore) BeginMultipart(context.Context, string, string) (string, error) {
	return "", nil
}
func (s *fakeObjectStore) PresignPart(context.Context, string, string, int, int64, time.Duration) (media.SignedPart, error) {
	return media.SignedPart{}, nil
}
func (s *fakeObjectStore) ListParts(context.Context, string, string) ([]media.UploadPart, error) {
	return nil, nil
}
func (s *fakeObjectStore) CompleteMultipart(context.Context, string, string, []media.UploadPart) error {
	return nil
}
func (s *fakeObjectStore) AbortMultipart(context.Context, string, string) error { return nil }

func TestRunBrowserUsesUniqueCachePathSelfHealsCDPAndExportsScreenshotDirectly(t *testing.T) {
	repo := newFakeRepo()
	objStore := &fakeObjectStore{}
	mediaRepo := &fakeMediaRepo{}
	mediaSvc := media.NewService(mediaRepo, objStore, nil)
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-screenshot-bytes")
	provider := &fakeProvider{
		state:     desktop.StatusRunning,
		openFiles: map[string][]byte{"/home/user/browser-1.png": pngBytes},
		runFn: func(command string) (desktop.CommandResult, error) {
			if strings.Contains(command, "cdp.py") {
				return desktop.CommandResult{
					ExitCode: 0,
					Stdout:   `{"results":[{"type":"screenshot","ok":true}],"screenshot_paths":["/home/user/browser-1.png"]}`,
				}, nil
			}
			return desktop.CommandResult{ExitCode: 0, Stdout: "ok"}, nil
		},
	}
	master := base64.StdEncoding.EncodeToString(make([]byte, 32))
	svc := desktop.NewService(repo, provider, &fakeBackup{}, nil, desktop.Config{
		TemplateID: "yuki-desktop-v1", MaxRuntime: 15 * time.Minute,
		ViewerBaseURL: "https://desk.example.test", SecretKey: "test-secret",
		MasterKey: master, Media: mediaSvc,
	})

	ctx := context.Background()
	userID, assistantID := uuid.New(), uuid.New()
	req := sandbox.BrowserRequest{Actions: []sandbox.BrowserAction{{Type: "screenshot"}}}

	res1, err := svc.RunBrowser(ctx, userID, assistantID, req)
	require.NoError(t, err)
	require.Len(t, res1.Screenshots, 1)
	require.Equal(t, int64(len(pngBytes)), res1.Screenshots[0].SizeBytes)
	require.Equal(t, "image/png", res1.Screenshots[0].ContentType)
	require.NotEmpty(t, res1.Screenshots[0].SHA256)
	require.Len(t, objStore.objects, 1)

	res2, err := svc.RunBrowser(ctx, userID, assistantID, req)
	require.NoError(t, err)
	require.Len(t, res2.Screenshots, 1)
	require.Len(t, objStore.objects, 2)

	// Each call writes to a unique path under /home/user/.cache/yuki/ (never sticky /tmp)
	// and cleans up the request file after cdp.py exits.
	require.Len(t, provider.writtenPaths, 2)
	require.True(t, strings.HasPrefix(provider.writtenPaths[0], "/home/user/.cache/yuki/cdp-request-"))
	require.True(t, strings.HasPrefix(provider.writtenPaths[1], "/home/user/.cache/yuki/cdp-request-"))
	require.NotEqual(t, provider.writtenPaths[0], provider.writtenPaths[1])
	require.Contains(t, provider.lastCommand, "127.0.0.1:${CDP_PORT}/json/version")
	require.Contains(t, provider.lastCommand, "rm -f ")
}

func TestExecShellPreservesOutputOnNonZeroAndSignal(t *testing.T) {
	repo := newFakeRepo()
	provider := &fakeProvider{
		state: desktop.StatusRunning,
		runFn: func(command string) (desktop.CommandResult, error) {
			switch {
			case strings.Contains(command, "fail-exit"):
				return desktop.CommandResult{ExitCode: 1, Status: "exit status 1", Stderr: "Traceback: boom\n"}, nil
			case strings.Contains(command, "kill-self"):
				return desktop.CommandResult{ExitCode: 0, Status: "signal: terminated", Stderr: "terminating\n"}, errors.New("signal: terminated")
			default:
				return desktop.CommandResult{ExitCode: 0, Stdout: "ok"}, nil
			}
		},
	}
	svc := newTestService(repo, provider, &fakeBackup{})
	ctx := context.Background()
	userID, assistantID := uuid.New(), uuid.New()

	res, err := svc.ExecShell(ctx, userID, assistantID, sandbox.ShellExecInput{Command: "fail-exit"})
	require.NoError(t, err)
	require.NotNil(t, res.ExitCode)
	require.Equal(t, 1, *res.ExitCode)
	require.Equal(t, "Traceback: boom\n", res.Output)

	_, err = svc.ExecShell(ctx, userID, assistantID, sandbox.ShellExecInput{Command: "kill-self"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "signal: terminated")
	require.Contains(t, err.Error(), "terminating")
}

var _ = errors.Is
