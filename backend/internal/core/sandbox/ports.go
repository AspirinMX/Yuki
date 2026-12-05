package sandbox

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/media"
)

// Repository persists per-assistant sandbox metadata in PostgreSQL.
type Repository interface {
	RequireActiveAssistant(ctx context.Context, userID, assistantID uuid.UUID) error
	GetByAssistant(ctx context.Context, userID, assistantID uuid.UUID) (Instance, error)
	WithAssistantLock(ctx context.Context, assistantID uuid.UUID, fn func(LifecycleStore) error) error
	ListMaintenanceCandidates(ctx context.Context, now time.Time, limit int) ([]Instance, error)
	MarkMaintenanceChecked(ctx context.Context, instanceID uuid.UUID, externalID string, now time.Time) error
	ListRunningForAVC(ctx context.Context, limit int) ([]Instance, error)
	MarkAVCChecked(ctx context.Context, instanceID uuid.UUID, externalID string, now time.Time) error
}

// LifecycleStore is scoped to the locked transaction for one assistant.
type LifecycleStore interface {
	RequireActiveAssistant(ctx context.Context, userID, assistantID uuid.UUID) error
	Retire(ctx context.Context, inst Instance, now time.Time) error
	GetByAssistant(ctx context.Context, userID, assistantID uuid.UUID) (Instance, error)
	Upsert(ctx context.Context, inst Instance) (Instance, error)
	HasGuestUse(ctx context.Context, instanceID uuid.UUID, externalID string, now time.Time) (bool, error)
	AddGuestUse(ctx context.Context, instanceID uuid.UUID, externalID string, leaseID uuid.UUID, expiresAt time.Time) error
	ReleaseGuestUse(ctx context.Context, leaseID uuid.UUID, externalID string, now time.Time) error
}

// CreateVMRequest instructs CubeSandbox to launch a KVM/PagetableVM microVM from an OCI template.
type CreateVMRequest struct {
	TemplateID     string
	Metadata       map[string]string
	EnvVars        map[string]string // Contains SANDBOX_AUTH_TOKEN injected strictly for yuki-sandboxd
	IdleTimeoutSec int
}

// Provider abstracts the CubeSandbox control plane (Create / Pause / Resume / Delete).
type Provider interface {
	SandboxState(ctx context.Context, externalSandboxID string) (string, error)
	DisableSandboxTimeout(ctx context.Context, externalSandboxID string) error
	CreateSandbox(ctx context.Context, req CreateVMRequest) (externalSandboxID string, err error)
	PauseSandbox(ctx context.Context, externalSandboxID string) (snapshotID string, err error)
	ResumeSandbox(ctx context.Context, externalSandboxID, snapshotID string, timeoutSec int) (resumedSandboxID string, err error)
	DeleteSandbox(ctx context.Context, externalSandboxID string) error
}

// GuestAVCReader polls the authenticated audit endpoint on a running instance.
type GuestAVCReader interface {
	ListAVCDenials(ctx context.Context, target GuestTarget) ([]string, error)
}

// GuestClient communicates with yuki-sandboxd (:49990) inside a running microVM via CubeProxy.
type GuestClient interface {
	OpenShell(ctx context.Context, target GuestTarget, cwd string, env map[string]string) (ShellOpenResult, error)
	ExecShell(ctx context.Context, target GuestTarget, sessionID, command, mode string, timeoutMS int) (ShellExecResult, error)
	PollShell(ctx context.Context, target GuestTarget, sessionID string, offset int64, waitMS, maxBytes int) (ShellPollResult, error)
	InteractShell(ctx context.Context, target GuestTarget, sessionID, input, signal string, closeSession bool) error

	ReadFile(ctx context.Context, target GuestTarget, path string, startLine, endLine, maxBytes int) (FileReadResult, error)
	ListFiles(ctx context.Context, target GuestTarget, path, glob string, maxEntries int) (FileListResult, error)
	WriteFile(ctx context.Context, target GuestTarget, path, content string) (FileWriteResult, error)
	EditFile(ctx context.Context, target GuestTarget, path string, edits []TextEdit, expectedSHA256 string) (FileEditResult, error)
	ImportFile(ctx context.Context, target GuestTarget, downloadURL, targetPath, expectedSHA256 string, expectedSize int64) (sizeBytes int64, sha256 string, resolvedPath string, err error)
	ExportFile(ctx context.Context, target GuestTarget, sourcePath, uploadURL, contentType string, maxBytes int64) (sizeBytes int64, sha256 string, detectedCT string, err error)
}

// MediaPort connects core/sandbox to core/media for zero-secret short-lived Presigned URL transfers.
type MediaPort interface {
	PrepareSandboxImport(ctx context.Context, userID, assetID uuid.UUID) (downloadURL, expectedSHA256, filename string, sizeBytes int64, err error)
	PrepareSandboxExport(ctx context.Context, userID uuid.UUID, filename, mimeType string) (media.Asset, string, error)
	CompleteSandboxExport(ctx context.Context, userID, assetID uuid.UUID) (media.Asset, error)
}
