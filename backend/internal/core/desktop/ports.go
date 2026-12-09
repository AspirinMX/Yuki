package desktop

import (
	"context"
	"io"
	"time"

	"github.com/google/uuid"
)

// Provider abstracts the E2B control and envd data planes.
type Provider interface {
	Create(ctx context.Context, spec CreateSpec) (ProviderSandbox, error)
	Get(ctx context.Context, externalID string) (ProviderSandbox, error)
	Connect(ctx context.Context, externalID string, timeout time.Duration) (ProviderSandbox, error)
	Pause(ctx context.Context, externalID string) error
	Kill(ctx context.Context, externalID string) error
	SetTimeout(ctx context.Context, externalID string, timeout time.Duration) error
	Run(ctx context.Context, externalID, envdToken, command, cwd string, env map[string]string) (CommandResult, error)
	OpenFile(ctx context.Context, externalID, envdToken, path string) (io.ReadCloser, error)
	WriteFile(ctx context.Context, externalID, envdToken, path string, r io.Reader) error
	GetHost(externalID string, port int) string
}

// ProviderSandbox is provider state, with the secrets required for envd access.
type ProviderSandbox struct {
	ID           string
	State        string
	EnvdToken    string
	TrafficToken string
	EndAt        time.Time
}

// CreateSpec is the provider-neutral desktop create request.
type CreateSpec struct {
	TemplateID      string
	Timeout         time.Duration
	CPUCount        int
	MemoryMB        int
	Metadata        map[string]string
	AllowPublic     bool
	ExposeLocalhost bool
	EgressProxy     *ProxySpec
	PausedRetention time.Duration
}

// ProxySpec is the E2B BYOP SOCKS5 configuration.
type ProxySpec struct {
	Address    string
	Username   string
	Password   string
	TLS        bool
	ServerName string
}

// CommandResult is a completed desktop command.
type CommandResult struct {
	PID      int
	Stdout   string
	Stderr   string
	ExitCode int
	Status   string
}

// Store is the transaction-scoped persistence surface used under the assistant lock.
type Store interface {
	GetByAssistant(ctx context.Context, userID, assistantID uuid.UUID) (Sandbox, error)
	GetByID(ctx context.Context, id uuid.UUID) (Sandbox, error)
	Upsert(ctx context.Context, in Sandbox) (Sandbox, error)
	RevokeViewerTickets(ctx context.Context, sandboxID uuid.UUID, now time.Time) error
	CreateViewerTicket(ctx context.Context, in ViewerTicket) error
	GetDataKey(ctx context.Context, userID uuid.UUID) (DataKey, error)
	PutDataKey(ctx context.Context, in DataKey) error
	CreateBackup(ctx context.Context, in Backup) error
	LatestBackup(ctx context.Context, sandboxID uuid.UUID) (Backup, error)
}

// Repository owns transactions and ticket lookup.
type Repository interface {
	WithAssistantLock(ctx context.Context, assistantID uuid.UUID, fn func(Store) error) error
	GetByAssistant(ctx context.Context, userID, assistantID uuid.UUID) (Sandbox, error)
	GetByID(ctx context.Context, id uuid.UUID) (Sandbox, error)
	ResolveViewerTicket(ctx context.Context, tokenHash string, now time.Time) (Sandbox, ViewerTicket, error)
	RevokeViewerTickets(ctx context.Context, sandboxID uuid.UUID, now time.Time) error
	AdminList(ctx context.Context, limit, offset int) ([]AdminSandbox, int, error)
}

// BackupManager stores and restores encrypted home archives.
type BackupManager interface {
	Backup(ctx context.Context, userID uuid.UUID, resticPassword string, data io.Reader) (BackupResult, error)
	Restore(ctx context.Context, userID uuid.UUID, resticPassword string) (io.ReadCloser, error)
	Verify(ctx context.Context, userID uuid.UUID, resticPassword, snapshotID string) error
}

// BackupResult is a restic snapshot.
type BackupResult struct {
	SnapshotID string
	SizeBytes  int64
}

// UsageRecorder opens and closes running-time segments for credit settlement.
type UsageRecorder interface {
	OpenSandboxUsage(ctx context.Context, userID, assistantID, sandboxID uuid.UUID, templateID string, at time.Time) error
	CloseSandboxUsage(ctx context.Context, sandboxID uuid.UUID, at time.Time) error
}
