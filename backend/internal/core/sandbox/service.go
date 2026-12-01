package sandbox

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/dot/internal/core/domain"
	"github.com/AspirinMX/dot/pkg/crypto"
	"github.com/AspirinMX/dot/pkg/id"
)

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
	repo     Repository
	provider Provider
	guest    GuestClient
	media    MediaPort
	cfg      Config
	nowFunc  func() time.Time
}

// NewService constructs a Sandbox lifecycle Service.
func NewService(repo Repository, provider Provider, guest GuestClient, mediaPort MediaPort, cfg Config) *Service {
	if strings.TrimSpace(cfg.TemplateID) == "" {
		cfg.TemplateID = "dot-sandbox-base-v1"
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
	return s.repo.Upsert(ctx, inst)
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
	if inst.ExternalSandboxID != "" && s.provider != nil {
		_ = s.provider.DeleteSandbox(ctx, inst.ExternalSandboxID)
	}
	inst.Status = StatusCold
	inst.ExternalSandboxID = ""
	inst.SnapshotID = ""
	inst.AuthTokenEnc = ""
	inst.UpdatedAt = s.nowFunc().UTC()
	return s.repo.Upsert(ctx, inst)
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
	_, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return ShellOpenResult{}, err
	}
	return s.guest.OpenShell(ctx, target, cwd, env)
}

func (s *Service) ExecShell(ctx context.Context, userID, assistantID uuid.UUID, in ShellExecInput) (ShellExecResult, error) {
	if strings.TrimSpace(in.Command) == "" {
		return ShellExecResult{}, domain.ValidationError("command is required")
	}
	_, target, err := s.EnsureRunning(ctx, userID, assistantID)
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
	return s.guest.ExecShell(ctx, target, sessionID, in.Command, in.Mode, in.TimeoutMS)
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
	_, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return err
	}
	return s.guest.InteractShell(ctx, target, sessionID, input, signal, closeSession)
}

// ===== File Operations =====

func (s *Service) ReadFile(ctx context.Context, userID, assistantID uuid.UUID, path string, startLine, endLine int) (FileReadResult, error) {
	_, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileReadResult{}, err
	}
	return s.guest.ReadFile(ctx, target, path, startLine, endLine, 0)
}

func (s *Service) ListFiles(ctx context.Context, userID, assistantID uuid.UUID, path, glob string) (FileListResult, error) {
	_, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileListResult{}, err
	}
	return s.guest.ListFiles(ctx, target, path, glob, 200)
}

func (s *Service) WriteFile(ctx context.Context, userID, assistantID uuid.UUID, path, content string) (FileWriteResult, error) {
	_, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileWriteResult{}, err
	}
	return s.guest.WriteFile(ctx, target, path, content)
}

func (s *Service) EditFile(ctx context.Context, userID, assistantID uuid.UUID, path string, edits []TextEdit, expectedSHA256 string) (FileEditResult, error) {
	_, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileEditResult{}, err
	}
	return s.guest.EditFile(ctx, target, path, edits, expectedSHA256)
}

// ImportAssetToSandbox verifies user ownership of assetID, signs a 3m Presigned GET URL,
// and instructs dot-sandboxd to stream-verify and save the file into /workspace.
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
	_, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileImportResult{}, err
	}
	sz, sha, resolved, err := s.guest.ImportFile(ctx, target, downloadURL, targetPath, expectedSHA, maxTransferBytes)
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
// streams the workspace file from dot-sandboxd into RustFS, and verifies it via HeadObject.
func (s *Service) ExportFileFromSandbox(ctx context.Context, userID, assistantID uuid.UUID, sourcePath, filename string) (FileExportResult, error) {
	if s.media == nil {
		return FileExportResult{}, domain.ValidationError("media service is not configured")
	}
	if strings.TrimSpace(sourcePath) == "" {
		return FileExportResult{}, domain.ValidationError("source_path is required")
	}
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

	_, target, err := s.EnsureRunning(ctx, userID, assistantID)
	if err != nil {
		return FileExportResult{}, err
	}

	sz, sha, detectedCT, err := s.guest.ExportFile(ctx, target, sourcePath, putURL, mimeType, maxTransferBytes)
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
