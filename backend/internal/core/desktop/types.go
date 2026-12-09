package desktop

import (
	"time"

	"github.com/google/uuid"
)

const (
	StatusCold         = "cold"
	StatusCreating     = "creating"
	StatusInitializing = "initializing"
	StatusRunning      = "running"
	StatusPausing      = "pausing"
	StatusPaused       = "paused"
	StatusResuming     = "resuming"
	StatusDestroying   = "destroying"
	StatusDestroyed    = "destroyed"
	StatusFailed       = "failed"
)

// Sandbox is the persisted lifecycle record for one assistant desktop.
type Sandbox struct {
	ID              uuid.UUID  `json:"id"`
	UserID          uuid.UUID  `json:"user_id"`
	AssistantID     uuid.UUID  `json:"assistant_id"`
	ExternalID      string     `json:"external_id,omitempty"`
	EnvdTokenEnc    string     `json:"-"`
	TrafficTokenEnc string     `json:"-"`
	VNCPasswordEnc  string     `json:"-"`
	TemplateID      string     `json:"template_id"`
	Status          string     `json:"status"`
	ErrorMessage    string     `json:"error_message,omitempty"`
	LastStartedAt   *time.Time `json:"last_started_at,omitempty"`
	PausedAt        *time.Time `json:"paused_at,omitempty"`
	LastBackupAt    *time.Time `json:"last_backup_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// AdminSandbox is a privacy-preserving admin list row.
type AdminSandbox struct {
	UserDisplay   string     `json:"user_display"`
	Username      string     `json:"username"`
	AssistantName string     `json:"assistant_name"`
	TemplateID    string     `json:"template_id"`
	Status        string     `json:"status"`
	ErrorMessage  string     `json:"error_message,omitempty"`
	LastStartedAt *time.Time `json:"last_started_at,omitempty"`
	PausedAt      *time.Time `json:"paused_at,omitempty"`
	LastBackupAt  *time.Time `json:"last_backup_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

// Viewer carries short-lived native RFB and control WebSocket credentials for one desktop.
type Viewer struct {
	RFBWSURL            string    `json:"rfb_ws_url"`
	ControlWSURL        string    `json:"control_ws_url"`
	VNCPassword         string    `json:"vnc_password"`
	ExpiresAt           time.Time `json:"expires_at"`
	RuntimeRemainingSec int       `json:"runtime_remaining_sec"`
}

// ViewerTicket is the persisted one-time viewer grant.
type ViewerTicket struct {
	ID        uuid.UUID `json:"id"`
	SandboxID uuid.UUID `json:"sandbox_id"`
	UserID    uuid.UUID `json:"user_id"`
	TokenHash string    `json:"-"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
}

// DataKey is the master-key-wrapped per-user DEK.
type DataKey struct {
	UserID     uuid.UUID  `json:"user_id"`
	KeyVersion int        `json:"key_version"`
	WrappedDEK []byte     `json:"-"`
	Nonce      []byte     `json:"-"`
	CreatedAt  time.Time  `json:"created_at"`
	RotatedAt  *time.Time `json:"rotated_at,omitempty"`
}

// Backup is one encrypted restic snapshot of the desktop home directory.
type Backup struct {
	ID               uuid.UUID  `json:"id"`
	UserID           uuid.UUID  `json:"user_id"`
	SandboxID        uuid.UUID  `json:"sandbox_id"`
	Kind             string     `json:"kind"`
	ResticSnapshotID string     `json:"restic_snapshot_id"`
	KeyVersion       int        `json:"key_version"`
	SizeBytes        int64      `json:"size_bytes"`
	CreatedAt        time.Time  `json:"created_at"`
	VerifiedAt       *time.Time `json:"verified_at,omitempty"`
}

// ProxyTarget is everything the VNC gateway needs for one live viewer.
type ProxyTarget struct {
	SandboxID       uuid.UUID
	ExternalID      string
	TrafficToken    string
	VNCPassword     string
	ViewerExpiresAt time.Time
}
