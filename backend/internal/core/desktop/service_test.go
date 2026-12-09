package desktop_test

import (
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
	state       string
	envdToken   string
	traffic     string
	created     int
	initRuns    int
	killed      bool
	lastCommand string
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
	return desktop.CommandResult{ExitCode: 0, Stdout: "ok"}, nil
}
func (p *fakeProvider) OpenFile(context.Context, string, string, string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("tar")), nil
}
func (p *fakeProvider) WriteFile(context.Context, string, string, string, io.Reader) error {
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

var _ = errors.Is
