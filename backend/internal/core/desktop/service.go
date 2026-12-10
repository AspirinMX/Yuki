package desktop

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
)

const (
	defaultMaxRuntime      = 15 * time.Minute
	defaultViewerTTL       = 10 * time.Minute
	defaultCPUs            = 2
	defaultMemoryMB        = 4096
	defaultPausedRetention = 30 * 24 * time.Hour
	homeArchivePath        = "/tmp/yuki-desktop-home.tgz"
)

// Config configures the desktop lifecycle service.
type Config struct {
	TemplateID      string
	MaxRuntime      time.Duration
	CPUCount        int
	MemoryMB        int
	PausedRetention time.Duration
	ViewerTTL       time.Duration
	ViewerBaseURL   string
	SecretKey       string
	MasterKey       string
	EgressProxy     *ProxySpec
	Media           *media.Service
}

// Service manages E2B desktop lifecycle, encrypted backups, and viewer tickets.
type Service struct {
	repo     Repository
	provider Provider
	backup   BackupManager
	usage    UsageRecorder
	media    *media.Service
	cfg      Config
	now      func() time.Time
	sessions sync.Map
}

// NewService constructs a desktop Service.
func NewService(repo Repository, provider Provider, backup BackupManager, usage UsageRecorder, cfg Config) *Service {
	if cfg.TemplateID == "" {
		cfg.TemplateID = "yuki-desktop-v1"
	}
	if cfg.MaxRuntime <= 0 || cfg.MaxRuntime > time.Hour {
		cfg.MaxRuntime = defaultMaxRuntime
	}
	if cfg.CPUCount <= 0 {
		cfg.CPUCount = defaultCPUs
	}
	if cfg.MemoryMB <= 0 {
		cfg.MemoryMB = defaultMemoryMB
	}
	if cfg.PausedRetention <= 0 {
		cfg.PausedRetention = defaultPausedRetention
	}
	if cfg.ViewerTTL <= 0 {
		cfg.ViewerTTL = defaultViewerTTL
	}
	cfg.ViewerBaseURL = strings.TrimRight(cfg.ViewerBaseURL, "/")
	if cfg.ViewerBaseURL == "" {
		cfg.ViewerBaseURL = "http://localhost:8080"
	}
	return &Service{repo: repo, provider: provider, backup: backup, usage: usage, media: cfg.Media, cfg: cfg, now: time.Now}
}

// Config returns the effective service configuration.
func (s *Service) Config() Config { return s.cfg }

// AdminList returns a privacy-preserving desktop inventory for the admin console.
func (s *Service) AdminList(ctx context.Context, limit, offset int) ([]AdminSandbox, int, error) {
	return s.repo.AdminList(ctx, limit, offset)
}

// Host returns the E2B public host for a sandbox port.
func (s *Service) Host(externalID string, port int) string {
	return s.provider.GetHost(externalID, port)
}

// GetStatus returns the current desktop state, reconciling an E2B auto-pause.
func (s *Service) GetStatus(ctx context.Context, userID, assistantID uuid.UUID) (Sandbox, error) {
	inst, err := s.repo.GetByAssistant(ctx, userID, assistantID)
	if errors.Is(err, domain.ErrNotFound) {
		return Sandbox{UserID: userID, AssistantID: assistantID, TemplateID: s.cfg.TemplateID, Status: StatusCold}, nil
	}
	if err != nil {
		return Sandbox{}, err
	}
	return s.reconcile(ctx, inst)
}

func (s *Service) reconcile(ctx context.Context, inst Sandbox) (Sandbox, error) {
	if inst.ExternalID == "" || (inst.Status != StatusRunning && inst.Status != StatusPaused) {
		return inst, nil
	}
	state, err := s.provider.Get(ctx, inst.ExternalID)
	if err != nil {
		return inst, nil
	}
	if state.State == StatusPaused && inst.Status == StatusRunning {
		now := s.now().UTC()
		inst.Status = StatusPaused
		inst.PausedAt = &now
		inst.UpdatedAt = now
		if s.usage != nil {
			_ = s.usage.CloseSandboxUsage(context.Background(), inst.ID, now)
		}
		err = s.repo.WithAssistantLock(ctx, inst.AssistantID, func(store Store) error {
			saved, err := store.Upsert(ctx, inst)
			inst = saved
			return err
		})
		return inst, err
	}
	if state.State == StatusRunning && inst.Status == StatusPaused {
		inst.Status = StatusRunning
		inst.UpdatedAt = s.now().UTC()
		err = s.repo.WithAssistantLock(ctx, inst.AssistantID, func(store Store) error {
			saved, err := store.Upsert(ctx, inst)
			inst = saved
			return err
		})
		return inst, err
	}
	return inst, nil
}

// EnsureRunning returns a running desktop, creating or resuming it as needed.
func (s *Service) EnsureRunning(ctx context.Context, userID, assistantID uuid.UUID) (Sandbox, error) {
	var out Sandbox
	err := s.repo.WithAssistantLock(ctx, assistantID, func(store Store) error {
		inst, err := store.GetByAssistant(ctx, userID, assistantID)
		if errors.Is(err, domain.ErrNotFound) {
			inst = Sandbox{ID: id.New(), UserID: userID, AssistantID: assistantID, Status: StatusCold, CreatedAt: s.now().UTC()}
		} else if err != nil {
			return err
		}
		if inst.ExternalID != "" {
			state, getErr := s.provider.Get(ctx, inst.ExternalID)
			if getErr == nil {
				switch state.State {
				case StatusRunning:
					inst.Status = StatusRunning
					if state.EnvdToken != "" {
						inst.EnvdTokenEnc = s.encryptOrEmpty(state.EnvdToken)
					}
					if state.TrafficToken != "" {
						inst.TrafficTokenEnc = s.encryptOrEmpty(state.TrafficToken)
					}
					saved, err := store.Upsert(ctx, inst)
					if err != nil {
						return err
					}
					out = saved
					s.openUsage(saved)
					return nil
				case StatusPaused:
					return s.resumeLocked(ctx, store, &inst, &out)
				}
			}
		}
		return s.createLocked(ctx, store, &inst, &out)
	})
	if err != nil {
		return Sandbox{}, err
	}
	return out, nil
}

// Start ensures a desktop is running and returns a short-lived viewer URL.
func (s *Service) Start(ctx context.Context, userID, assistantID uuid.UUID) (Viewer, error) {
	if _, err := s.EnsureRunning(ctx, userID, assistantID); err != nil {
		return Viewer{}, err
	}
	return s.IssueViewer(ctx, userID, assistantID)
}

// Pause gracefully closes Chrome, backs up the home directory, and pauses E2B.
func (s *Service) Pause(ctx context.Context, userID, assistantID uuid.UUID) (Sandbox, error) {
	var out Sandbox
	err := s.repo.WithAssistantLock(ctx, assistantID, func(store Store) error {
		inst, err := store.GetByAssistant(ctx, userID, assistantID)
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if inst.Status == StatusPaused {
			out = inst
			return nil
		}
		if inst.Status != StatusRunning || inst.ExternalID == "" {
			return domain.ValidationError("desktop is not running")
		}
		if state, stateErr := s.provider.Get(ctx, inst.ExternalID); stateErr == nil && state.State == StatusPaused {
			now := s.now().UTC()
			inst.Status = StatusPaused
			inst.PausedAt = &now
			inst.UpdatedAt = now
			if s.usage != nil {
				_ = s.usage.CloseSandboxUsage(context.Background(), inst.ID, now)
			}
			out, err = store.Upsert(ctx, inst)
			return err
		}
		inst.Status = StatusPausing
		inst.UpdatedAt = s.now().UTC()
		if _, err := store.Upsert(ctx, inst); err != nil {
			return err
		}
		if err := store.RevokeViewerTickets(ctx, inst.ID, s.now().UTC()); err != nil {
			return err
		}
		if err := s.archiveHome(ctx, store, inst, "pause"); err != nil {
			inst.Status = StatusRunning
			inst.ErrorMessage = err.Error()
			inst.UpdatedAt = s.now().UTC()
			_, _ = store.Upsert(ctx, inst)
			return fmt.Errorf("backup before pause: %w", err)
		}
		if err := s.provider.Pause(ctx, inst.ExternalID); err != nil {
			inst.Status = StatusRunning
			inst.ErrorMessage = err.Error()
			inst.UpdatedAt = s.now().UTC()
			_, _ = store.Upsert(ctx, inst)
			return fmt.Errorf("pause desktop: %w", err)
		}
		now := s.now().UTC()
		inst.Status = StatusPaused
		inst.PausedAt = &now
		inst.ErrorMessage = ""
		inst.UpdatedAt = now
		saved, err := store.Upsert(ctx, inst)
		if err != nil {
			return err
		}
		if s.usage != nil {
			_ = s.usage.CloseSandboxUsage(context.Background(), inst.ID, now)
		}
		out = saved
		return nil
	})
	return out, err
}

// Destroy backs up, verifies, and permanently kills the desktop.
func (s *Service) Destroy(ctx context.Context, userID, assistantID uuid.UUID) error {
	return s.repo.WithAssistantLock(ctx, assistantID, func(store Store) error {
		inst, err := store.GetByAssistant(ctx, userID, assistantID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if inst.ExternalID == "" {
			return nil
		}
		inst.Status = StatusDestroying
		inst.UpdatedAt = s.now().UTC()
		if _, err := store.Upsert(ctx, inst); err != nil {
			return err
		}
		_ = store.RevokeViewerTickets(ctx, inst.ID, s.now().UTC())
		// A timeout-paused sandbox cannot execute commands. Resume it briefly so
		// the final encrypted backup runs before the irreversible kill.
		if state, stateErr := s.provider.Get(ctx, inst.ExternalID); stateErr == nil && state.State == StatusPaused {
			resumed, resumeErr := s.provider.Connect(ctx, inst.ExternalID, s.cfg.MaxRuntime)
			if resumeErr != nil {
				return fmt.Errorf("resume paused desktop for destroy: %w", resumeErr)
			}
			if resumed.EnvdToken != "" {
				inst.EnvdTokenEnc = s.encryptOrEmpty(resumed.EnvdToken)
			}
			if resumed.TrafficToken != "" {
				inst.TrafficTokenEnc = s.encryptOrEmpty(resumed.TrafficToken)
			}
		}
		if err := s.archiveHome(ctx, store, inst, "destroy"); err != nil {
			inst.Status = StatusRunning
			inst.ErrorMessage = err.Error()
			inst.UpdatedAt = s.now().UTC()
			_, _ = store.Upsert(ctx, inst)
			return fmt.Errorf("backup before destroy: %w", err)
		}
		if err := s.provider.Kill(ctx, inst.ExternalID); err != nil {
			inst.Status = StatusRunning
			inst.ErrorMessage = err.Error()
			inst.UpdatedAt = s.now().UTC()
			_, _ = store.Upsert(ctx, inst)
			return fmt.Errorf("kill desktop: %w", err)
		}
		now := s.now().UTC()
		inst.Status = StatusDestroyed
		inst.ExternalID = ""
		inst.EnvdTokenEnc = ""
		inst.TrafficTokenEnc = ""
		inst.UpdatedAt = now
		_, err = store.Upsert(ctx, inst)
		if s.usage != nil {
			_ = s.usage.CloseSandboxUsage(context.Background(), inst.ID, now)
		}
		return err
	})
}

// PauseDeletedAssistantSandbox is the chat deactivation hook. Deleting an
// assistant destroys its desktop after the final encrypted backup.
func (s *Service) PauseDeletedAssistantSandbox(ctx context.Context, userID, assistantID uuid.UUID) error {
	return s.Destroy(ctx, userID, assistantID)
}

// IssueViewer creates a short-lived VNC ticket for the running desktop.
func (s *Service) IssueViewer(ctx context.Context, userID, assistantID uuid.UUID) (Viewer, error) {
	var viewer Viewer
	err := s.repo.WithAssistantLock(ctx, assistantID, func(store Store) error {
		inst, err := store.GetByAssistant(ctx, userID, assistantID)
		if err != nil {
			return err
		}
		if inst.Status != StatusRunning || inst.ExternalID == "" {
			return domain.ValidationError("desktop is not running")
		}
		password, err := s.decryptRequired(inst.VNCPasswordEnc)
		if err != nil {
			return fmt.Errorf("decrypt VNC password: %w", err)
		}
		token, err := crypto.RandomToken(32)
		if err != nil {
			return err
		}
		expires := s.now().UTC().Add(s.cfg.ViewerTTL)
		if err := store.CreateViewerTicket(ctx, ViewerTicket{
			ID: id.New(), SandboxID: inst.ID, UserID: userID,
			TokenHash: hashToken(token), ExpiresAt: expires, CreatedAt: s.now().UTC(),
		}); err != nil {
			return err
		}
		remaining := int(s.cfg.MaxRuntime.Seconds())
		if inst.LastStartedAt != nil {
			rem := int(s.cfg.MaxRuntime.Seconds() - s.now().UTC().Sub(*inst.LastStartedAt).Seconds())
			if rem < 0 {
				rem = 0
			}
			if rem < remaining {
				remaining = rem
			}
		}
		wsBase := viewerWSBaseURL(s.cfg.ViewerBaseURL)
		ticketPath := "/api/v1/desktop/" + url.PathEscape(token)
		viewer = Viewer{
			RFBWSURL:            wsBase + ticketPath + "/ws/rfb",
			ControlWSURL:        wsBase + ticketPath + "/ws/control",
			VNCPassword:         password,
			ExpiresAt:           expires,
			RuntimeRemainingSec: remaining,
		}
		return nil
	})
	if err != nil {
		return Viewer{}, err
	}
	return viewer, nil
}

func viewerWSBaseURL(httpBase string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(httpBase), "/")
	switch {
	case strings.HasPrefix(trimmed, "https://"):
		return "wss://" + strings.TrimPrefix(trimmed, "https://")
	case strings.HasPrefix(trimmed, "http://"):
		return "ws://" + strings.TrimPrefix(trimmed, "http://")
	default:
		return trimmed
	}
}

// ResolveViewer validates a ticket and returns the proxy target.
func (s *Service) ResolveViewer(ctx context.Context, token string) (ProxyTarget, error) {
	inst, ticket, err := s.repo.ResolveViewerTicket(ctx, hashToken(token), s.now().UTC())
	if err != nil {
		return ProxyTarget{}, err
	}
	if inst.Status != StatusRunning || inst.ExternalID == "" {
		return ProxyTarget{}, domain.ValidationError("desktop is not running")
	}
	traffic, err := s.decryptOrEmpty(inst.TrafficTokenEnc)
	if err != nil {
		return ProxyTarget{}, err
	}
	password, err := s.decryptOrEmpty(inst.VNCPasswordEnc)
	if err != nil {
		return ProxyTarget{}, err
	}
	return ProxyTarget{SandboxID: inst.ID, ExternalID: inst.ExternalID, TrafficToken: traffic, VNCPassword: password, ViewerExpiresAt: ticket.ExpiresAt}, nil
}

func (s *Service) createLocked(ctx context.Context, store Store, inst *Sandbox, out *Sandbox) error {
	now := s.now().UTC()
	password, err := crypto.RandomToken(6)
	if err != nil {
		return err
	}
	inst.Status = StatusCreating
	inst.TemplateID = s.cfg.TemplateID
	inst.CreatedAt = nonZero(inst.CreatedAt, now)
	inst.UpdatedAt = now
	inst.VNCPasswordEnc = s.encryptOrEmpty(password)
	if _, err := store.Upsert(ctx, *inst); err != nil {
		return err
	}

	spec := CreateSpec{
		TemplateID: s.cfg.TemplateID, Timeout: s.cfg.MaxRuntime,
		CPUCount: s.cfg.CPUCount, MemoryMB: s.cfg.MemoryMB,
		Metadata: map[string]string{
			"user_id": inst.UserID.String(), "assistant_id": inst.AssistantID.String(),
			"yuki_desktop": "1",
		},
		ExposeLocalhost: false, AllowPublic: false,
		EgressProxy: s.cfg.EgressProxy, PausedRetention: s.cfg.PausedRetention,
	}
	created, err := s.provider.Create(ctx, spec)
	if err != nil {
		inst.Status = StatusFailed
		inst.ErrorMessage = err.Error()
		inst.UpdatedAt = s.now().UTC()
		_, _ = store.Upsert(ctx, *inst)
		return fmt.Errorf("create e2b desktop: %w", err)
	}
	inst.ExternalID = created.ID
	inst.EnvdTokenEnc = s.encryptOrEmpty(created.EnvdToken)
	inst.TrafficTokenEnc = s.encryptOrEmpty(created.TrafficToken)
	inst.Status = StatusInitializing
	inst.UpdatedAt = s.now().UTC()
	if _, err := store.Upsert(ctx, *inst); err != nil {
		_ = s.provider.Kill(context.WithoutCancel(ctx), created.ID)
		return err
	}

	// Restore the latest encrypted home archive before starting Chrome, so a
	// freshly created desktop resumes with the user's profile and files.
	if backup, err := store.LatestBackup(ctx, inst.ID); err == nil && backup.ID != uuid.Nil && s.backup != nil {
		if err := s.restoreLocked(ctx, store, *inst, backup); err != nil {
			inst.Status = StatusFailed
			inst.ErrorMessage = err.Error()
			inst.UpdatedAt = s.now().UTC()
			_, _ = store.Upsert(ctx, *inst)
			_ = s.provider.Kill(context.WithoutCancel(ctx), created.ID)
			return fmt.Errorf("restore desktop: %w", err)
		}
	}

	if err := s.initDesktop(ctx, *inst, password); err != nil {
		inst.Status = StatusFailed
		inst.ErrorMessage = err.Error()
		inst.UpdatedAt = s.now().UTC()
		_, _ = store.Upsert(ctx, *inst)
		_ = s.provider.Kill(context.WithoutCancel(ctx), created.ID)
		return fmt.Errorf("initialize desktop: %w", err)
	}
	now = s.now().UTC()
	inst.Status = StatusRunning
	inst.LastStartedAt = &now
	inst.ErrorMessage = ""
	inst.UpdatedAt = now
	saved, err := store.Upsert(ctx, *inst)
	if err != nil {
		return err
	}
	*out = saved
	s.openUsage(saved)
	return nil
}

func (s *Service) resumeLocked(ctx context.Context, store Store, inst *Sandbox, out *Sandbox) error {
	state, err := s.provider.Connect(ctx, inst.ExternalID, s.cfg.MaxRuntime)
	if err != nil {
		return fmt.Errorf("resume e2b desktop: %w", err)
	}
	inst.Status = StatusResuming
	inst.UpdatedAt = s.now().UTC()
	if state.EnvdToken != "" {
		inst.EnvdTokenEnc = s.encryptOrEmpty(state.EnvdToken)
	}
	if state.TrafficToken != "" {
		inst.TrafficTokenEnc = s.encryptOrEmpty(state.TrafficToken)
	}
	if _, err := store.Upsert(ctx, *inst); err != nil {
		return err
	}
	password, err := s.decryptRequired(inst.VNCPasswordEnc)
	if err != nil {
		return err
	}
	if err := s.initDesktop(ctx, *inst, password); err != nil {
		return fmt.Errorf("reinitialize desktop: %w", err)
	}
	now := s.now().UTC()
	inst.Status = StatusRunning
	inst.LastStartedAt = &now
	inst.PausedAt = nil
	inst.ErrorMessage = ""
	inst.UpdatedAt = now
	saved, err := store.Upsert(ctx, *inst)
	if err != nil {
		return err
	}
	*out = saved
	s.openUsage(saved)
	return nil
}

func (s *Service) initDesktop(ctx context.Context, inst Sandbox, password string) error {
	token, err := s.decryptRequired(inst.EnvdTokenEnc)
	if err != nil {
		return err
	}
	// crypto.RandomToken returns URL-safe base64 characters only, so the value
	// is safe to place directly in the shell environment assignment.
	cmd := "VNC_PASSWORD=" + password + " /opt/yuki/init-desktop.sh"
	res, err := s.provider.Run(ctx, inst.ExternalID, token, cmd, "/home/user", nil)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("init-desktop exit %d: %s", res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	return nil
}

func (s *Service) archiveHome(ctx context.Context, store Store, inst Sandbox, kind string) error {
	if s.backup == nil {
		return errors.New("backup manager is not configured")
	}
	token, err := s.decryptRequired(inst.EnvdTokenEnc)
	if err != nil {
		return err
	}
	// Close Chrome before the archive to keep its SQLite/LevelDB files coherent.
	_, _ = s.provider.Run(ctx, inst.ExternalID, token, "pkill -TERM -x google-chrome 2>/dev/null || true; sleep 2", "/home/user", nil)
	res, err := s.provider.Run(ctx, inst.ExternalID, token, homeArchiveCommand(), "/home/user", nil)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("archive home exit %d: %s", res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	reader, err := s.provider.OpenFile(ctx, inst.ExternalID, token, homeArchivePath)
	if err != nil {
		return err
	}
	defer reader.Close()
	key, err := s.userDataKey(ctx, store, inst.UserID)
	if err != nil {
		return err
	}
	dek, err := s.unwrapDataKey(key)
	if err != nil {
		return err
	}
	result, err := s.backup.Backup(ctx, inst.UserID, resticPassword(dek), reader)
	if err != nil {
		return err
	}
	if err := s.backup.Verify(ctx, inst.UserID, resticPassword(dek), result.SnapshotID); err != nil {
		return fmt.Errorf("verify backup: %w", err)
	}
	now := s.now().UTC()
	if err := store.CreateBackup(ctx, Backup{
		ID: id.New(), UserID: inst.UserID, SandboxID: inst.ID, Kind: kind,
		ResticSnapshotID: result.SnapshotID, KeyVersion: key.KeyVersion,
		SizeBytes: result.SizeBytes, CreatedAt: now, VerifiedAt: &now,
	}); err != nil {
		return err
	}
	inst.LastBackupAt = &now
	inst.UpdatedAt = now
	_, err = store.Upsert(ctx, inst)
	return err
}

func (s *Service) restoreLocked(ctx context.Context, store Store, inst Sandbox, backup Backup) error {
	if s.backup == nil {
		return errors.New("backup manager is not configured")
	}
	key, err := s.userDataKey(ctx, store, inst.UserID)
	if err != nil {
		return err
	}
	if key.KeyVersion != backup.KeyVersion {
		return fmt.Errorf("backup key version %d does not match user key version %d", backup.KeyVersion, key.KeyVersion)
	}
	dek, err := s.unwrapDataKey(key)
	if err != nil {
		return err
	}
	reader, err := s.backup.Restore(ctx, inst.UserID, resticPassword(dek))
	if err != nil {
		return err
	}
	defer reader.Close()
	token, err := s.decryptRequired(inst.EnvdTokenEnc)
	if err != nil {
		return err
	}
	restorePath := fmt.Sprintf("/tmp/yuki-desktop-restore-%s.tgz", id.New().String())
	if err := s.provider.WriteFile(ctx, inst.ExternalID, token, restorePath, reader); err != nil {
		return err
	}
	cmd := fmt.Sprintf("tar -xzf %q -C /home/user; rc=$?; rm -f %q; exit $rc", restorePath, restorePath)
	res, err := s.provider.Run(ctx, inst.ExternalID, token, cmd, "/home/user", nil)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("restore exit %d: %s", res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	return nil
}

func (s *Service) userDataKey(ctx context.Context, store Store, userID uuid.UUID) (DataKey, error) {
	key, err := store.GetDataKey(ctx, userID)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return DataKey{}, err
	}
	master, err := s.masterKey()
	if err != nil {
		return DataKey{}, err
	}
	dek := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, dek); err != nil {
		return DataKey{}, err
	}
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return DataKey{}, err
	}
	block, err := aes.NewCipher(master)
	if err != nil {
		return DataKey{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return DataKey{}, err
	}
	wrapped := gcm.Seal(nil, nonce, dek, nil)
	key = DataKey{UserID: userID, KeyVersion: 1, WrappedDEK: wrapped, Nonce: nonce, CreatedAt: s.now().UTC()}
	if err := store.PutDataKey(ctx, key); err != nil {
		return DataKey{}, err
	}
	// Another assistant for the same user may have won the insert race.
	stored, err := store.GetDataKey(ctx, userID)
	if err != nil {
		return DataKey{}, err
	}
	return stored, nil
}

func (s *Service) dataKeyPlain(ctx context.Context, store Store, userID uuid.UUID) ([]byte, error) {
	key, err := s.userDataKey(ctx, store, userID)
	if err != nil {
		return nil, err
	}
	return s.unwrapDataKey(key)
}

func (s *Service) unwrapDataKey(key DataKey) ([]byte, error) {
	master, err := s.masterKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(master)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, key.Nonce, key.WrappedDEK, nil)
}

func (s *Service) masterKey() ([]byte, error) {
	raw := strings.TrimSpace(s.cfg.MasterKey)
	if raw == "" {
		return nil, errors.New("YUKI_MASTER_KEY is not configured")
	}
	if b, err := base64.StdEncoding.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	if b, err := hex.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	return nil, errors.New("YUKI_MASTER_KEY must be 32-byte base64 or hex")
}

func (s *Service) openUsage(inst Sandbox) {
	if s.usage == nil {
		return
	}
	_ = s.usage.OpenSandboxUsage(context.Background(), inst.UserID, inst.AssistantID, inst.ID, inst.TemplateID, s.now().UTC())
}

func (s *Service) encryptOrEmpty(plain string) string {
	if plain == "" {
		return ""
	}
	ct, err := crypto.EncryptAESGCM(s.secretKey(), []byte(plain))
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(ct)
}

func (s *Service) decryptOrEmpty(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", err
	}
	pt, err := crypto.DecryptAESGCM(s.secretKey(), raw)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

func (s *Service) decryptRequired(enc string) (string, error) {
	if enc == "" {
		return "", errors.New("encrypted secret is empty")
	}
	return s.decryptOrEmpty(enc)
}

func (s *Service) secretKey() []byte {
	if strings.TrimSpace(s.cfg.SecretKey) != "" {
		return crypto.DeriveKey32(s.cfg.SecretKey)
	}
	if b, err := s.masterKey(); err == nil {
		return b
	}
	return crypto.DeriveKey32("yuki-desktop-dev-secret")
}

func resticPassword(dek []byte) string {
	sum := sha256.Sum256(dek)
	return hex.EncodeToString(sum[:])
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func homeArchiveCommand() string {
	excludes := []string{
		"--exclude='./.cache'",
		"--exclude='./.config/google-chrome-yuki/Cache'",
		"--exclude='./.config/google-chrome-yuki/Code Cache'",
		"--exclude='./.config/google-chrome-yuki/GPUCache'",
		"--exclude='./.config/google-chrome-yuki/ShaderCache'",
		"--exclude='./.config/google-chrome-yuki/Crash Reports'",
	}
	return "tar --warning=no-file-changed " + strings.Join(excludes, " ") + " -czf " + homeArchivePath + " -C /home/user . || [ $? -eq 1 ]"
}

func nonZero(t, fallback time.Time) time.Time {
	if t.IsZero() {
		return fallback
	}
	return t
}
