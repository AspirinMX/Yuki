package media

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	UploadStatusPending  = "pending"
	UploadStatusUploaded = "uploaded"
	UploadStatusFailed   = "failed"
	SweepWorkflowName    = "MediaUploadSweepWorkflow"

	MaxUploadBytes  = 2 * 1024 * 1024 * 1024
	UploadPartBytes = 16 * 1024 * 1024
	MaxVisionBytes  = 32 * 1024 * 1024
	MaxVisionEdge   = 4000
)

// AssetMeta captures image dimensions or document/audio metadata.
type AssetMeta struct {
	Width      int `json:"width,omitempty"`
	Height     int `json:"height,omitempty"`
	DurationMS int `json:"duration_ms,omitempty"`
	PageCount  int `json:"page_count,omitempty"`
}

// Asset represents a user-owned media object stored in RustFS.
// No openai_file_id or remote URL is ever sent to OpenAI; bytes are hydrated to Base64 Data URIs on demand.
type Asset struct {
	ID              uuid.UUID       `json:"id"`
	UserID          uuid.UUID       `json:"user_id"`
	SHA256          string          `json:"sha256"`
	MimeType        string          `json:"mime_type"`
	Filename        string          `json:"filename"`
	SizeBytes       int64           `json:"size_bytes"`
	Bucket          string          `json:"bucket"`
	StorageKey      string          `json:"storage_key"`
	ThumbnailKey    string          `json:"thumbnail_key,omitempty"`
	Meta            AssetMeta       `json:"meta"`
	RawMeta         json.RawMessage `json:"-"`
	UploadStatus    string          `json:"upload_status"`
	CreatedAt       time.Time       `json:"created_at"`
	MultipartID     string          `json:"-"`
	UploadExpiresAt *time.Time      `json:"-"`
}

// InitUploadResult declares the upload session and the expected partitioning.
type InitUploadResult struct {
	Asset     Asset     `json:"asset"`
	PartBytes int64     `json:"part_bytes"`
	ExpiresAt time.Time `json:"expires_at"`
}

type UploadPart struct {
	Number int
	Size   int64
	ETag   string
}

type SignedPart struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
}

// DownloadURLs returns short-lived presigned RustFS GET URLs strictly for client display (never sent to OpenAI).
type DownloadURLs struct {
	AssetID      uuid.UUID `json:"asset_id"`
	URL          string    `json:"url"`
	ThumbnailURL string    `json:"thumbnail_url,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
}
