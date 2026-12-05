package sandbox

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
)

// AuditRecorder emits high-volume sandbox_call and selinux_avc audit records via Outbox -> Kafka.
type AuditRecorder interface {
	RecordHighVolume(ctx context.Context, ev audit.Event) error
	RecordSELinuxAVC(ctx context.Context, userID, assistantID, sandboxID, rawLine string) (audit.SELinuxAVC, bool, error)
}

// SELinuxPolicyReader checks whether active risk policy requires auto-killing a sandbox on SELinux AVC denial.
type SELinuxPolicyReader interface {
	ShouldAutoKillOnSELinuxAVC() bool
}

const (
	defaultIdleTimeoutSec = 900 // 15 minutes
	maxTransferBytes      = 100 * 1024 * 1024
)

// EgressConfig describes the upstream SOCKS5 proxy injected into each microVM.
type EgressConfig struct {
	Socks5Addr     string
	Socks5Port     int
	Socks5Username string
	Socks5Password string
	Socks5UDPAddr  string
	Socks5UDPMode  string
	DNSMode        string
}

// EnvVars returns the CubeSandbox create-time environment for the egress tunnel.
// Credentials and optional fields are omitted when empty so the image defaults
// remain in effect.
func (e EgressConfig) EnvVars() map[string]string {
	if strings.TrimSpace(e.Socks5Addr) == "" {
		return nil
	}
	port := e.Socks5Port
	if port <= 0 {
		port = 1080
	}
	udpMode := e.Socks5UDPMode
	if udpMode == "" {
		udpMode = "udp"
	}
	dnsMode := e.DNSMode
	if dnsMode == "" {
		dnsMode = "mapdns"
	}
	env := map[string]string{
		"SANDBOX_EGRESS_SOCKS5_ADDR":     e.Socks5Addr,
		"SANDBOX_EGRESS_SOCKS5_PORT":     strconv.Itoa(port),
		"SANDBOX_EGRESS_SOCKS5_UDP_MODE": udpMode,
		"SANDBOX_EGRESS_DNS_MODE":        dnsMode,
	}
	if e.Socks5Username != "" {
		env["SANDBOX_EGRESS_SOCKS5_USERNAME"] = e.Socks5Username
	}
	if e.Socks5Password != "" {
		env["SANDBOX_EGRESS_SOCKS5_PASSWORD"] = e.Socks5Password
	}
	if e.Socks5UDPAddr != "" {
		env["SANDBOX_EGRESS_SOCKS5_UDP_ADDR"] = e.Socks5UDPAddr
	}
	return env
}

// Config configures the sandbox lifecycle service.
type Config struct {
	TemplateID     string
	IdleTimeoutSec int
	EncryptionKey  string
	Egress         EgressConfig
}

// Service manages per-assistant 3-state sandbox lifecycle (cold -> running <-> paused)
// and orchestrates all shell, file, and zero-secret RustFS presigned import/export operations.
type Service struct {
	repo      Repository
	provider  Provider
	guest     GuestClient
	media     MediaPort
	auditSink AuditRecorder
	avcPolicy SELinuxPolicyReader
	cfg       Config
	nowFunc   func() time.Time
}

// WithAuditAndRisk attaches optional high-volume sandbox_call/selinux_avc auditing and SELinux auto-kill policy.
func (s *Service) WithAuditAndRisk(auditSink AuditRecorder, avcPolicy SELinuxPolicyReader) *Service {
	s.auditSink = auditSink
	s.avcPolicy = avcPolicy
	return s
}

func (s *Service) recordSandboxAudit(ctx context.Context, userID, assistantID uuid.UUID, sandboxID, action string, err error, meta map[string]any) {
	if s.auditSink == nil {
		return
	}
	outcome := audit.OutcomeSuccess
	severity := audit.SeverityInfo
	if err != nil {
		outcome = audit.OutcomeFailure
		severity = audit.SeverityWarn
		if meta == nil {
			meta = map[string]any{}
		}
		meta["error"] = err.Error()
	}
	metaBytes, _ := json.Marshal(meta)
	_ = s.auditSink.RecordHighVolume(ctx, audit.Event{
		Category:     audit.CategorySandboxCall,
		Action:       action,
		Severity:     severity,
		Outcome:      outcome,
		ActorType:    audit.ActorSandbox,
		ActorID:      userID.String(),
		TargetUserID: userID.String(),
		AssistantID:  assistantID.String(),
		SandboxID:    sandboxID,
		ResourceType: "sandbox",
		ResourceID:   sandboxID,
		Metadata:     metaBytes,
	})
}

// HandleSELinuxAVC parses a raw Linux SELinux AVC denial emitted by a sandbox, records a
// critical selinux_avc audit event, and immediately destroys/resets the sandbox if the active
// risk policy enables selinux_avc.auto_kill_on_avc.
func (s *Service) HandleSELinuxAVC(ctx context.Context, userID, assistantID uuid.UUID, sandboxID, rawLine string) (audit.SELinuxAVC, bool, error) {
	var (
		parsed audit.SELinuxAVC
		ok     bool
		err    error
	)
	if s.auditSink != nil {
		parsed, ok, err = s.auditSink.RecordSELinuxAVC(ctx, userID.String(), assistantID.String(), sandboxID, rawLine)
	} else {
		parsed, ok = audit.ParseSELinuxAVC(rawLine)
	}
	if !ok {
		return audit.SELinuxAVC{}, false, err
	}
	if !parsed.Permissive && s.avcPolicy != nil && s.avcPolicy.ShouldAutoKillOnSELinuxAVC() {
		_, resetErr := s.reset(ctx, userID, assistantID, sandboxID)
		if resetErr != nil && err == nil {
			err = resetErr
		}
	}
	return parsed, true, err
}

// NewService constructs a Sandbox lifecycle Service.
func NewService(repo Repository, provider Provider, guest GuestClient, mediaPort MediaPort, cfg Config) *Service {
	if strings.TrimSpace(cfg.TemplateID) == "" {
		cfg.TemplateID = "yuki-sandbox-base-v1"
	}
	if cfg.IdleTimeoutSec <= 0 {
		cfg.IdleTimeoutSec = defaultIdleTimeoutSec
	}
	return &Service{
		repo:     repo,
		provider: provider,
		guest:    guest,
		media:    mediaPort,
		cfg:      cfg,
		nowFunc:  time.Now,
	}
}

// GetStatus returns the assistant's current sandbox lifecycle state (returning a Cold descriptor if never created).
func (s *Service) GetStatus(ctx context.Context, userID, assistantID uuid.UUID) (Instance, error) {
	if err := s.repo.RequireActiveAssistant(ctx, userID, assistantID); err != nil {
		return Instance{}, err
	}
	inst, err := s.repo.GetByAssistant(ctx, userID, assistantID)
	if errors.Is(err, domain.ErrNotFound) {
		return Instance{
			UserID:         userID,
			AssistantID:    assistantID,
			Provider:       ProviderCubeSandbox,
			TemplateID:     s.cfg.TemplateID,
			Status:         StatusCold,
			IdleTimeoutSec: s.cfg.IdleTimeoutSec,
		}, nil
	}
	return inst, err
}

const guestUseTimeout = 15 * time.Minute

// EnsureRunning resolves the live instance without executing a guest operation.
func (s *Service) EnsureRunning(ctx context.Context, userID, assistantID uuid.UUID) (Instance, GuestTarget, error) {
	return s.ensureRunning(ctx, userID, assistantID, uuid.Nil)
}

func (s *Service) beginGuestUse(ctx context.Context, userID, assistantID uuid.UUID) (Instance, GuestTarget, func(), error) {
	leaseID := id.New()
	inst, target, err := s.ensureRunning(ctx, userID, assistantID, leaseID)
	if err != nil {
		return Instance{}, GuestTarget{}, nil, err
	}
	return inst, target, func() {
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		// A lease left behind by a failed release is reclaimed after its deadline.
		_ = s.repo.WithAssistantLock(finishCtx, assistantID, func(store LifecycleStore) error {
			return store.ReleaseGuestUse(finishCtx, leaseID, inst.ExternalSandboxID, s.nowFunc().UTC())
		})
	}, nil
}

func (s *Service) ensureRunning(ctx context.Context, userID, assistantID, leaseID uuid.UUID) (Instance, GuestTarget, error) {
	if s.provider == nil || s.guest == nil {
		return Instance{}, GuestTarget{}, domain.ValidationError("cloud sandbox provider is not configured")
	}

	var inst Instance
	var token string
	err := s.repo.WithAssistantLock(ctx, assistantID, func(store LifecycleStore) error {
		var err error
		inst, token, err = s.resolveRunning(ctx, store, userID, assistantID, leaseID)
		return err
	})
	if err != nil {
		return Instance{}, GuestTarget{}, err
	}
	return inst, GuestTarget{ExternalSandboxID: inst.ExternalSandboxID, AuthToken: token}, nil
}

func (s *Service) resolveRunning(ctx context.Context, store LifecycleStore, userID, assistantID, leaseID uuid.UUID) (Instance, string, error) {
	if err := store.RequireActiveAssistant(ctx, userID, assistantID); err != nil {
		return Instance{}, "", err
	}
	inst, err := store.GetByAssistant(ctx, userID, assistantID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return Instance{}, "", err
	}
	if inst.ExternalSandboxID != "" {
		state, stateErr := s.provider.SandboxState(ctx, inst.ExternalSandboxID)
		if stateErr == nil && state == StatusRunning {
			stateErr = s.adoptProviderTimeout(ctx, &inst)
			if stateErr == nil {
				return s.saveRunning(ctx, store, inst, leaseID)
			}
		}
		switch {
		case stateErr == nil && state == StatusPaused, errors.Is(stateErr, domain.ErrNotFound) && inst.SnapshotID != "":
			timeoutSec := -1
			if inst.ProviderTimeoutSec > 0 {
				timeoutSec = s.providerTimeoutSec()
			}
			resumedID, resumeErr := s.provider.ResumeSandbox(ctx, inst.ExternalSandboxID, inst.SnapshotID, timeoutSec)
			if resumeErr == nil {
				if resumedID != "" {
					inst.ExternalSandboxID = resumedID
				}
				inst.ProviderTimeoutSec = timeoutSec
				return s.saveRunning(ctx, store, inst, leaseID)
			}
			if !errors.Is(resumeErr, domain.ErrNotFound) {
				return Instance{}, "", fmt.Errorf("resume cubesandbox: %w", resumeErr)
			}
		case stateErr != nil && !errors.Is(stateErr, domain.ErrNotFound):
			return Instance{}, "", fmt.Errorf("inspect cubesandbox: %w", stateErr)
		case stateErr == nil:
			return Instance{}, "", fmt.Errorf("cubesandbox state %q is not ready", state)
		}
	}
	return s.createSandbox(ctx, store, userID, assistantID, leaseID, inst)
}

func (s *Service) saveRunning(ctx context.Context, store LifecycleStore, inst Instance, leaseID uuid.UUID) (Instance, string, error) {
	token, err := s.decryptToken(inst.AuthTokenEnc)
	if err != nil {
		return Instance{}, "", fmt.Errorf("decrypt sandbox auth token: %w", err)
	}
	now := s.nowFunc().UTC()
	inst.LastActiveAt = &now
	inst.UpdatedAt = now
	inst.Status = StatusRunning
	inst.IdleTimeoutSec = s.cfg.IdleTimeoutSec
	saved, err := s.saveGuestUse(ctx, store, inst, leaseID)
	return saved, token, err
}

func (s *Service) providerTimeoutSec() int {
	// Leave time for the worker to snapshot first and for an in-flight guest request to finish.
	return s.cfg.IdleTimeoutSec + int(guestUseTimeout.Seconds())
}

func (s *Service) adoptProviderTimeout(ctx context.Context, inst *Instance) error {
	if inst.ProviderTimeoutSec != 0 {
		return nil
	}
	// Earlier instances used CubeSandbox's kill-on-timeout policy, even after a manual pause.
	if err := s.provider.DisableSandboxTimeout(ctx, inst.ExternalSandboxID); err != nil {
		return err
	}
	inst.ProviderTimeoutSec = -1
	return nil
}

func (s *Service) createSandbox(ctx context.Context, store LifecycleStore, userID, assistantID, leaseID uuid.UUID, inst Instance) (Instance, string, error) {
	rawToken, err := generateRandomToken(32)
	if err != nil {
		return Instance{}, "", fmt.Errorf("generate sandbox auth token: %w", err)
	}
	encToken, err := s.encryptToken(rawToken)
	if err != nil {
		return Instance{}, "", fmt.Errorf("encrypt sandbox auth token: %w", err)
	}
	envVars := map[string]string{"SANDBOX_AUTH_TOKEN": rawToken}
	for k, v := range s.cfg.Egress.EnvVars() {
		envVars[k] = v
	}
	extID, err := s.provider.CreateSandbox(ctx, CreateVMRequest{
		TemplateID: s.cfg.TemplateID,
		Metadata: map[string]string{
			"user_id":      userID.String(),
			"assistant_id": assistantID.String(),
		},
		EnvVars:        envVars,
		IdleTimeoutSec: s.providerTimeoutSec(),
	})
	if err != nil {
		return Instance{}, "", fmt.Errorf("create cubesandbox microvm: %w", err)
	}

	now := s.nowFunc().UTC()
	if inst.ID == uuid.Nil {
		inst.ID = id.New()
		inst.CreatedAt = now
	}
	inst.UserID, inst.AssistantID = userID, assistantID
	inst.Provider = ProviderCubeSandbox
	inst.ExternalSandboxID = extID
	inst.SnapshotID = ""
	inst.TemplateID = s.cfg.TemplateID
	inst.AuthTokenEnc = encToken
	inst.Status = StatusRunning
	inst.IdleTimeoutSec = s.cfg.IdleTimeoutSec
	inst.ProviderTimeoutSec = s.providerTimeoutSec()
	inst.LastActiveAt = &now
	inst.UpdatedAt = now
	saved, err := s.saveGuestUse(ctx, store, inst, leaseID)
	if err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = s.provider.DeleteSandbox(cleanupCtx, extID)
		return Instance{}, "", err
	}
	return saved, rawToken, nil
}

func (s *Service) saveGuestUse(ctx context.Context, store LifecycleStore, inst Instance, leaseID uuid.UUID) (Instance, error) {
	saved, err := store.Upsert(ctx, inst)
	if err != nil || leaseID == uuid.Nil {
		return saved, err
	}
	err = store.AddGuestUse(ctx, saved.ID, saved.ExternalSandboxID, leaseID, s.nowFunc().UTC().Add(guestUseTimeout))
	return saved, err
}

// Pause snapshots and hibernates a running sandbox to release CPU and RAM.
func (s *Service) Pause(ctx context.Context, userID, assistantID uuid.UUID) (Instance, error) {
	inst, _, err := s.pause(ctx, userID, assistantID, "")
	return inst, err
}

func (s *Service) pause(ctx context.Context, userID, assistantID uuid.UUID, idleExternalID string) (Instance, bool, error) {
	var inst Instance
	var paused bool
	err := s.repo.WithAssistantLock(ctx, assistantID, func(store LifecycleStore) error {
		if err := store.RequireActiveAssistant(ctx, userID, assistantID); err != nil {
			return err
		}
		var err error
		inst, err = store.GetByAssistant(ctx, userID, assistantID)
		if err != nil || inst.ExternalSandboxID == "" {
			return err
		}
		if s.provider == nil {
			return domain.ValidationError("cloud sandbox provider is not configured")
		}
		now := s.nowFunc().UTC()
		if idleExternalID != "" {
			if inst.ExternalSandboxID != idleExternalID {
				return nil
			}
			if inst.Status != StatusRunning || inst.LastActiveAt == nil ||
				now.Before(inst.LastActiveAt.Add(time.Duration(inst.IdleTimeoutSec)*time.Second)) {
				if inst.ProviderTimeoutSec != 0 {
					return nil
				}
				inst, err = s.protectLegacySandbox(ctx, store, inst, now)
				return err
			}
		} else if inst.Status != StatusRunning {
			return nil
		}
		active, err := store.HasGuestUse(ctx, inst.ID, inst.ExternalSandboxID, now)
		if err != nil {
			return err
		}
		if active {
			if idleExternalID == "" {
				return fmt.Errorf("%w: sandbox is in use", domain.ErrConflict)
			}
			return nil
		}
		inst, paused, err = s.pauseInstance(ctx, store, inst)
		return err
	})
	if paused {
		s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.lifecycle.pause", err, map[string]any{
			"snapshot_id": inst.SnapshotID,
		})
	}
	return inst, paused && err == nil, err
}

func (s *Service) protectLegacySandbox(ctx context.Context, store LifecycleStore, inst Instance, now time.Time) (Instance, error) {
	if err := s.adoptProviderTimeout(ctx, &inst); err != nil {
		if !errors.Is(err, domain.ErrNotFound) {
			return inst, fmt.Errorf("protect legacy sandbox timeout: %w", err)
		}
		inst = missingInstance(inst)
	}
	inst.UpdatedAt = now
	return store.Upsert(ctx, inst)
}

func (s *Service) pauseInstance(ctx context.Context, store LifecycleStore, inst Instance) (Instance, bool, error) {
	state, err := s.provider.SandboxState(ctx, inst.ExternalSandboxID)
	if err == nil && (state == StatusRunning || state == StatusPaused) {
		err = s.adoptProviderTimeout(ctx, &inst)
	}
	if err == nil {
		switch state {
		case StatusRunning:
			var snapshotID string
			snapshotID, err = s.provider.PauseSandbox(ctx, inst.ExternalSandboxID)
			if err == nil && snapshotID != "" {
				inst.SnapshotID = snapshotID
			}
		case StatusPaused:
		default:
			return inst, false, fmt.Errorf("cubesandbox state %q is not ready for pause", state)
		}
	}
	didPause := err == nil
	switch {
	case err == nil:
		inst.Status = StatusPaused
	case errors.Is(err, domain.ErrNotFound):
		inst = missingInstance(inst)
	default:
		return inst, false, fmt.Errorf("pause cubesandbox: %w", err)
	}
	inst.UpdatedAt = s.nowFunc().UTC()
	saved, err := store.Upsert(ctx, inst)
	return saved, didPause, err
}

func missingInstance(inst Instance) Instance {
	if inst.SnapshotID == "" {
		return coldInstance(inst)
	}
	// An explicit resume can still attempt to recover the saved snapshot.
	inst.Status = StatusPaused
	if inst.ProviderTimeoutSec == 0 {
		inst.ProviderTimeoutSec = -1
	}
	return inst
}

func coldInstance(inst Instance) Instance {
	inst.Status = StatusCold
	inst.ExternalSandboxID = ""
	inst.SnapshotID = ""
	inst.AuthTokenEnc = ""
	inst.ProviderTimeoutSec = 0
	inst.LastActiveAt = nil
	return inst
}

// Reset retires the current sandbox. The next use boots a clean template.
func (s *Service) Reset(ctx context.Context, userID, assistantID uuid.UUID) (Instance, error) {
	return s.reset(ctx, userID, assistantID, "")
}

func (s *Service) reset(ctx context.Context, userID, assistantID uuid.UUID, expectedExternalID string) (Instance, error) {
	var retired Instance
	err := s.repo.WithAssistantLock(ctx, assistantID, func(store LifecycleStore) error {
		if err := store.RequireActiveAssistant(ctx, userID, assistantID); err != nil {
			return err
		}
		inst, err := store.GetByAssistant(ctx, userID, assistantID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if inst.ExternalSandboxID == "" || (expectedExternalID != "" && inst.ExternalSandboxID != expectedExternalID) {
			return nil
		}
		retired, err = s.retireInstance(ctx, store, inst)
		return err
	})
	if retired.ExternalSandboxID != "" {
		s.recordSandboxAudit(ctx, userID, assistantID, retired.ExternalSandboxID, "sandbox.lifecycle.reset", err, nil)
	}
	if err != nil {
		return Instance{}, err
	}
	return s.GetStatus(ctx, userID, assistantID)
}

// PauseDeletedAssistantSandbox retires the current instance for a recorded assistant deletion.
func (s *Service) PauseDeletedAssistantSandbox(ctx context.Context, userID, assistantID uuid.UUID) error {
	return s.repo.WithAssistantLock(ctx, assistantID, func(store LifecycleStore) error {
		inst, err := store.GetByAssistant(ctx, userID, assistantID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		_, err = s.retireInstance(ctx, store, inst)
		return err
	})
}

func (s *Service) retireInstance(ctx context.Context, store LifecycleStore, inst Instance) (Instance, error) {
	if inst.ExternalSandboxID != "" {
		if s.provider == nil {
			return inst, domain.ValidationError("cloud sandbox provider is not configured")
		}
		state, err := s.provider.SandboxState(ctx, inst.ExternalSandboxID)
		if err == nil {
			switch state {
			case StatusRunning, StatusPaused:
				err = s.adoptProviderTimeout(ctx, &inst)
			default:
				return inst, fmt.Errorf("cubesandbox state %q is not ready for retirement", state)
			}
		}
		if err == nil && state == StatusRunning {
			var snapshotID string
			snapshotID, err = s.provider.PauseSandbox(ctx, inst.ExternalSandboxID)
			if err == nil && snapshotID != "" {
				inst.SnapshotID = snapshotID
			}
		}
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return inst, fmt.Errorf("retire cubesandbox: %w", err)
		}
		if err == nil {
			inst.Status = StatusPaused
		}
	}
	return inst, store.Retire(ctx, inst, s.nowFunc().UTC())
}

// PauseIdleSandboxes pauses confirmed idle instances and reconciles instances the provider removed.
func (s *Service) PauseIdleSandboxes(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 50
	}
	idleList, err := s.repo.ListMaintenanceCandidates(ctx, s.nowFunc().UTC(), limit)
	if err != nil {
		return 0, err
	}
	var paused int
	var failures []error
	for _, inst := range idleList {
		if err := ctx.Err(); err != nil {
			return paused, errors.Join(append(failures, err)...)
		}
		_, didPause, err := s.pause(ctx, inst.UserID, inst.AssistantID, inst.ExternalSandboxID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			failures = append(failures, fmt.Errorf("pause sandbox %s: %w", inst.ID, err))
		}
		if didPause {
			paused++
		}
		if err := s.repo.MarkMaintenanceChecked(ctx, inst.ID, inst.ExternalSandboxID, s.nowFunc().UTC()); err != nil {
			failures = append(failures, fmt.Errorf("mark sandbox %s checked: %w", inst.ID, err))
		}
	}
	return paused, errors.Join(failures...)
}

// ===== Shell Operations =====

func (s *Service) OpenShell(ctx context.Context, userID, assistantID uuid.UUID, cwd string, env map[string]string) (ShellOpenResult, error) {
	inst, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return ShellOpenResult{}, err
	}
	defer release()
	res, err := s.guest.OpenShell(ctx, target, cwd, env)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.shell.open", err, map[string]any{
		"cwd":        cwd,
		"session_id": res.SessionID,
	})
	return res, err
}

func (s *Service) ExecShell(ctx context.Context, userID, assistantID uuid.UUID, in ShellExecInput) (ShellExecResult, error) {
	if strings.TrimSpace(in.Command) == "" {
		return ShellExecResult{}, domain.ValidationError("command is required")
	}
	inst, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return ShellExecResult{}, err
	}
	defer release()
	sessionID := strings.TrimSpace(in.SessionID)
	if sessionID == "" {
		opened, err := s.guest.OpenShell(ctx, target, "", nil)
		if err != nil {
			return ShellExecResult{}, err
		}
		sessionID = opened.SessionID
	}
	res, err := s.guest.ExecShell(ctx, target, sessionID, in.Command, in.Mode, in.TimeoutMS)
	cmdPreview := in.Command
	if len(cmdPreview) > 512 {
		cmdPreview = cmdPreview[:512] + "...[truncated]"
	}
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.shell.exec", err, map[string]any{
		"session_id": sessionID,
		"mode":       in.Mode,
		"command":    cmdPreview,
		"status":     res.Status,
		"exit_code":  res.ExitCode,
	})
	return res, err
}

func (s *Service) PollShell(ctx context.Context, userID, assistantID uuid.UUID, sessionID string, offset int64, waitMS int) (ShellPollResult, error) {
	if strings.TrimSpace(sessionID) == "" {
		return ShellPollResult{}, domain.ValidationError("session_id is required")
	}
	_, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return ShellPollResult{}, err
	}
	defer release()
	return s.guest.PollShell(ctx, target, sessionID, offset, waitMS, 0)
}

func (s *Service) InteractShell(ctx context.Context, userID, assistantID uuid.UUID, sessionID, input, signal string, closeSession bool) error {
	if strings.TrimSpace(sessionID) == "" {
		return domain.ValidationError("session_id is required")
	}
	inst, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return err
	}
	defer release()
	err = s.guest.InteractShell(ctx, target, sessionID, input, signal, closeSession)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.shell.interact", err, map[string]any{
		"session_id": sessionID,
		"signal":     signal,
		"close":      closeSession,
	})
	return err
}

// ===== File Operations =====

func (s *Service) ReadFile(ctx context.Context, userID, assistantID uuid.UUID, path string, startLine, endLine int) (FileReadResult, error) {
	inst, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return FileReadResult{}, err
	}
	defer release()
	res, err := s.guest.ReadFile(ctx, target, path, startLine, endLine, 0)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.file.read", err, map[string]any{
		"path": path,
	})
	return res, err
}

func (s *Service) ListFiles(ctx context.Context, userID, assistantID uuid.UUID, path, glob string) (FileListResult, error) {
	inst, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return FileListResult{}, err
	}
	defer release()
	res, err := s.guest.ListFiles(ctx, target, path, glob, 200)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.file.list", err, map[string]any{
		"path": path,
		"glob": glob,
	})
	return res, err
}

func (s *Service) WriteFile(ctx context.Context, userID, assistantID uuid.UUID, path, content string) (FileWriteResult, error) {
	inst, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return FileWriteResult{}, err
	}
	defer release()
	res, err := s.guest.WriteFile(ctx, target, path, content)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.file.write", err, map[string]any{
		"path":  path,
		"bytes": len(content),
	})
	return res, err
}

func (s *Service) EditFile(ctx context.Context, userID, assistantID uuid.UUID, path string, edits []TextEdit, expectedSHA256 string) (FileEditResult, error) {
	inst, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return FileEditResult{}, err
	}
	defer release()
	res, err := s.guest.EditFile(ctx, target, path, edits, expectedSHA256)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.file.edit", err, map[string]any{
		"path":        path,
		"edits_count": len(edits),
	})
	return res, err
}

// ImportAssetToSandbox verifies user ownership of assetID, signs a short-lived Presigned GET URL,
// and instructs yuki-sandboxd to stream-verify and save the file into /workspace.
func (s *Service) ImportAssetToSandbox(ctx context.Context, userID, assistantID, assetID uuid.UUID, targetPath string) (FileImportResult, error) {
	if s.media == nil {
		return FileImportResult{}, domain.ValidationError("media service is not configured")
	}
	downloadURL, expectedSHA, filename, expectedSize, err := s.media.PrepareSandboxImport(ctx, userID, assetID)
	if err != nil {
		return FileImportResult{}, err
	}
	if expectedSize < 0 || expectedSize > media.MaxUploadBytes {
		return FileImportResult{}, domain.ValidationError("asset exceeds sandbox import size limit")
	}
	if strings.TrimSpace(targetPath) == "" {
		targetPath = filepath.Join("imports", filename)
	}
	inst, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return FileImportResult{}, err
	}
	defer release()
	sz, sha, resolved, err := s.guest.ImportFile(ctx, target, downloadURL, targetPath, expectedSHA, expectedSize)
	if err == nil && sz != expectedSize {
		err = fmt.Errorf("imported file size %d differs from asset size %d", sz, expectedSize)
	}
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.file.import", err, map[string]any{
		"asset_id":   assetID.String(),
		"path":       resolved,
		"size_bytes": sz,
	})
	if err != nil {
		return FileImportResult{}, err
	}
	return FileImportResult{
		AssetID:   assetID,
		Path:      resolved,
		SizeBytes: sz,
		SHA256:    sha,
	}, nil
}

// ExportFileFromSandbox issues a 3m Presigned PUT URL for a new pending RustFS media asset,
// streams the workspace file from yuki-sandboxd into RustFS, and verifies it via HeadObject.
func (s *Service) ExportFileFromSandbox(ctx context.Context, userID, assistantID uuid.UUID, sourcePath, filename string) (FileExportResult, error) {
	if s.media == nil {
		return FileExportResult{}, domain.ValidationError("media service is not configured")
	}
	if strings.TrimSpace(sourcePath) == "" {
		return FileExportResult{}, domain.ValidationError("source_path is required")
	}
	inst, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return FileExportResult{}, err
	}
	defer release()
	return s.exportFile(ctx, userID, assistantID, inst, target, sourcePath, filename, maxTransferBytes)
}

func (s *Service) exportFile(ctx context.Context, userID, assistantID uuid.UUID, inst Instance, target GuestTarget, sourcePath, filename string, maxBytes int64) (FileExportResult, error) {
	outName := strings.TrimSpace(filename)
	if outName == "" {
		outName = filepath.Base(sourcePath)
	}
	mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(outName)))
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	pendingAsset, putURL, err := s.media.PrepareSandboxExport(ctx, userID, outName, mimeType)
	if err != nil {
		return FileExportResult{}, err
	}

	sz, sha, detectedCT, err := s.guest.ExportFile(ctx, target, sourcePath, putURL, mimeType, maxBytes)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.file.export", err, map[string]any{
		"source_path": sourcePath,
		"filename":    outName,
		"size_bytes":  sz,
	})
	if err != nil {
		return FileExportResult{}, err
	}

	completed, err := s.media.CompleteSandboxExport(ctx, userID, pendingAsset.ID)
	if err != nil {
		return FileExportResult{}, fmt.Errorf("verify exported asset in rustfs: %w", err)
	}
	return FileExportResult{
		AssetID:     completed.ID,
		Filename:    completed.Filename,
		SourcePath:  sourcePath,
		SizeBytes:   sz,
		SHA256:      sha,
		ContentType: detectedCT,
	}, nil
}

func (s *Service) encryptToken(plain string) (string, error) {
	if s.cfg.EncryptionKey == "" {
		return plain, nil
	}
	ct, err := crypto.EncryptAESGCM(crypto.DeriveKey32(s.cfg.EncryptionKey), []byte(plain))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(ct), nil
}

func (s *Service) decryptToken(enc string) (string, error) {
	if s.cfg.EncryptionKey == "" {
		return enc, nil
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return "", err
	}
	b, err := crypto.DecryptAESGCM(crypto.DeriveKey32(s.cfg.EncryptionKey), raw)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func generateRandomToken(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
