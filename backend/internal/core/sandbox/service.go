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
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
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

// Config configures the sandbox lifecycle service.
type Config struct {
	TemplateID     string
	IdleTimeoutSec int
	EncryptionKey  string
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
	if s.avcPolicy != nil && s.avcPolicy.ShouldAutoKillOnSELinuxAVC() {
		_, resetErr := s.Reset(ctx, userID, assistantID)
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

// EnsureRunning wakes a cold or paused assistant sandbox on demand and returns its authenticated GuestTarget.
func (s *Service) EnsureRunning(ctx context.Context, userID, assistantID uuid.UUID) (Instance, GuestTarget, error) {
	if s.provider == nil || s.guest == nil {
		return Instance{}, GuestTarget{}, domain.ValidationError("cloud sandbox provider is not configured")
	}

	now := s.nowFunc().UTC()
	inst, err := s.repo.GetByAssistant(ctx, userID, assistantID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return Instance{}, GuestTarget{}, err
	}

	// Fast path: already running.
	if err == nil && inst.Status == StatusRunning && inst.ExternalSandboxID != "" {
		tok, decErr := s.decryptToken(inst.AuthTokenEnc)
		if decErr == nil {
			_ = s.repo.TouchActivity(ctx, inst.ID, now)
			inst.LastActiveAt = &now
			return inst, GuestTarget{ExternalSandboxID: inst.ExternalSandboxID, AuthToken: tok}, nil
		}
	}

	// Resume path: paused with snapshot_id.
	if err == nil && inst.Status == StatusPaused && inst.ExternalSandboxID != "" {
		tok, decErr := s.decryptToken(inst.AuthTokenEnc)
		if decErr == nil {
			resumedID, rErr := s.provider.ResumeSandbox(ctx, inst.ExternalSandboxID, inst.SnapshotID, s.cfg.IdleTimeoutSec)
			if rErr == nil {
				if resumedID != "" {
					inst.ExternalSandboxID = resumedID
				}
				inst.Status = StatusRunning
				inst.LastActiveAt = &now
				inst.UpdatedAt = now
				saved, uErr := s.repo.Upsert(ctx, inst)
				if uErr != nil {
					return Instance{}, GuestTarget{}, uErr
				}
				return saved, GuestTarget{ExternalSandboxID: saved.ExternalSandboxID, AuthToken: tok}, nil
			}
		}
	}

	// Cold start path: generate fresh 256-bit per-sandbox token, encrypt at rest, create MicroVM.
	rawToken, err := generateRandomToken(32)
	if err != nil {
		return Instance{}, GuestTarget{}, fmt.Errorf("generate sandbox auth token: %w", err)
	}
	encToken, err := s.encryptToken(rawToken)
	if err != nil {
		return Instance{}, GuestTarget{}, fmt.Errorf("encrypt sandbox auth token: %w", err)
	}

	extID, err := s.provider.CreateSandbox(ctx, CreateVMRequest{
		TemplateID: s.cfg.TemplateID,
		Metadata: map[string]string{
			"user_id":      userID.String(),
			"assistant_id": assistantID.String(),
		},
		EnvVars: map[string]string{
			"SANDBOX_AUTH_TOKEN": rawToken,
		},
		IdleTimeoutSec: s.cfg.IdleTimeoutSec,
	})
	if err != nil {
		return Instance{}, GuestTarget{}, fmt.Errorf("create cubesandbox microvm: %w", err)
	}

	recordID := id.New()
	createdAt := now
	if inst.ID != uuid.Nil {
		recordID = inst.ID
		createdAt = inst.CreatedAt
	}
	next := Instance{
		ID:                recordID,
		UserID:            userID,
		AssistantID:       assistantID,
		Provider:          ProviderCubeSandbox,
		ExternalSandboxID: extID,
		SnapshotID:        "",
		TemplateID:        s.cfg.TemplateID,
		Status:            StatusRunning,
		AuthTokenEnc:      encToken,
		IdleTimeoutSec:    s.cfg.IdleTimeoutSec,
		LastActiveAt:      &now,
		CreatedAt:         createdAt,
		UpdatedAt:         now,
	}
	saved, err := s.repo.Upsert(ctx, next)
	if err != nil {
		_ = s.provider.DeleteSandbox(ctx, extID)
		return Instance{}, GuestTarget{}, err
	}
	return saved, GuestTarget{ExternalSandboxID: saved.ExternalSandboxID, AuthToken: rawToken}, nil
}

// Pause snapshots and hibernates a running sandbox to release CPU & RAM while preserving /workspace.
func (s *Service) Pause(ctx context.Context, userID, assistantID uuid.UUID) (Instance, error) {
	inst, err := s.repo.GetByAssistant(ctx, userID, assistantID)
	if err != nil {
		return Instance{}, err
	}
	if inst.Status != StatusRunning || inst.ExternalSandboxID == "" {
		return inst, nil
	}
	snapID, err := s.provider.PauseSandbox(ctx, inst.ExternalSandboxID)
	if err != nil {
		return Instance{}, fmt.Errorf("pause cubesandbox: %w", err)
	}
	inst.Status = StatusPaused
	inst.SnapshotID = snapID
	inst.UpdatedAt = s.nowFunc().UTC()
	saved, err := s.repo.Upsert(ctx, inst)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.lifecycle.pause", err, map[string]any{
		"snapshot_id": snapID,
	})
	return saved, err
}

// Reset destroys the current sandbox & snapshot so the next tool call boots a clean OCI template.
func (s *Service) Reset(ctx context.Context, userID, assistantID uuid.UUID) (Instance, error) {
	inst, err := s.repo.GetByAssistant(ctx, userID, assistantID)
	if errors.Is(err, domain.ErrNotFound) {
		return s.GetStatus(ctx, userID, assistantID)
	}
	if err != nil {
		return Instance{}, err
	}
	prevExtID := inst.ExternalSandboxID
	if inst.ExternalSandboxID != "" && s.provider != nil {
		_ = s.provider.DeleteSandbox(ctx, inst.ExternalSandboxID)
	}
	inst.Status = StatusCold
	inst.ExternalSandboxID = ""
	inst.SnapshotID = ""
	inst.AuthTokenEnc = ""
	inst.UpdatedAt = s.nowFunc().UTC()
	saved, err := s.repo.Upsert(ctx, inst)
	s.recordSandboxAudit(ctx, userID, assistantID, prevExtID, "sandbox.lifecycle.reset", err, nil)
	return saved, err
}

// PauseIdleSandboxes pauses running sandboxes whose idle deadline has expired (invoked by background reaper).
func (s *Service) PauseIdleSandboxes(ctx context.Context, limit int) (int, error) {
	if limit <= 0 {
		limit = 50
	}
	idleList, err := s.repo.ListIdleRunning(ctx, s.nowFunc().UTC(), limit)
	if err != nil {
		return 0, err
	}
	paused := 0
	for _, inst := range idleList {
		if _, err := s.Pause(ctx, inst.UserID, inst.AssistantID); err == nil {
			paused++
		}
	}
	return paused, nil
}

// ===== Shell Operations =====

func (s *Service) OpenShell(ctx context.Context, userID, assistantID uuid.UUID, cwd string, env map[string]string) (ShellOpenResult, error) {
	inst, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return ShellOpenResult{}, err
	}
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
	inst, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return ShellExecResult{}, err
	}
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
	_, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return ShellPollResult{}, err
	}
	return s.guest.PollShell(ctx, target, sessionID, offset, waitMS, 0)
}

func (s *Service) InteractShell(ctx context.Context, userID, assistantID uuid.UUID, sessionID, input, signal string, closeSession bool) error {
	if strings.TrimSpace(sessionID) == "" {
		return domain.ValidationError("session_id is required")
	}
	inst, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return err
	}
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
	inst, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileReadResult{}, err
	}
	res, err := s.guest.ReadFile(ctx, target, path, startLine, endLine, 0)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.file.read", err, map[string]any{
		"path": path,
	})
	return res, err
}

func (s *Service) ListFiles(ctx context.Context, userID, assistantID uuid.UUID, path, glob string) (FileListResult, error) {
	inst, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileListResult{}, err
	}
	res, err := s.guest.ListFiles(ctx, target, path, glob, 200)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.file.list", err, map[string]any{
		"path": path,
		"glob": glob,
	})
	return res, err
}

func (s *Service) WriteFile(ctx context.Context, userID, assistantID uuid.UUID, path, content string) (FileWriteResult, error) {
	inst, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileWriteResult{}, err
	}
	res, err := s.guest.WriteFile(ctx, target, path, content)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.file.write", err, map[string]any{
		"path":  path,
		"bytes": len(content),
	})
	return res, err
}

func (s *Service) EditFile(ctx context.Context, userID, assistantID uuid.UUID, path string, edits []TextEdit, expectedSHA256 string) (FileEditResult, error) {
	inst, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileEditResult{}, err
	}
	res, err := s.guest.EditFile(ctx, target, path, edits, expectedSHA256)
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.file.edit", err, map[string]any{
		"path":        path,
		"edits_count": len(edits),
	})
	return res, err
}

// ImportAssetToSandbox verifies user ownership of assetID, signs a 3m Presigned GET URL,
// and instructs yuki-sandboxd to stream-verify and save the file into /workspace.
func (s *Service) ImportAssetToSandbox(ctx context.Context, userID, assistantID, assetID uuid.UUID, targetPath string) (FileImportResult, error) {
	if s.media == nil {
		return FileImportResult{}, domain.ValidationError("media service is not configured")
	}
	downloadURL, expectedSHA, filename, _, err := s.media.PrepareSandboxImport(ctx, userID, assetID)
	if err != nil {
		return FileImportResult{}, err
	}
	if strings.TrimSpace(targetPath) == "" {
		targetPath = filepath.Join("imports", filename)
	}
	inst, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileImportResult{}, err
	}
	sz, sha, resolved, err := s.guest.ImportFile(ctx, target, downloadURL, targetPath, expectedSHA, maxTransferBytes)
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
	inst, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileExportResult{}, err
	}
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

	completed, err := s.media.CompletePresignedUpload(ctx, userID, pendingAsset.ID)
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
