package sandbox

import "github.com/google/uuid"

// ShellOpenResult returns a newly opened reusable PTY shell session.
type ShellOpenResult struct {
	SessionID string `json:"session_id"`
	Cwd       string `json:"cwd"`
	State     string `json:"state"`
}

// ShellExecInput configures a command run inside a persistent shell session.
type ShellExecInput struct {
	SessionID string `json:"session_id,omitempty"`
	Command   string `json:"command"`
	Mode      string `json:"mode,omitempty"` // sync | async
	TimeoutMS int    `json:"timeout_ms,omitempty"`
}

// ShellExecResult reports completion or auto-downgraded async handle.
type ShellExecResult struct {
	SessionID  string `json:"session_id"`
	ExecID     string `json:"exec_id"`
	Status     string `json:"status"` // completed | running
	ExitCode   *int   `json:"exit_code,omitempty"`
	Cwd        string `json:"cwd"`
	Output     string `json:"output"`
	NextOffset int64  `json:"next_offset"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// ShellPollResult returns incremental output from an async shell session.
type ShellPollResult struct {
	SessionID  string `json:"session_id"`
	ExecID     string `json:"exec_id,omitempty"`
	Status     string `json:"status"`
	ExitCode   *int   `json:"exit_code,omitempty"`
	Cwd        string `json:"cwd"`
	Output     string `json:"output"`
	NextOffset int64  `json:"next_offset"`
	EOF        bool   `json:"eof"`
}

// FileReadResult holds a bounded text read from the sandbox workspace.
type FileReadResult struct {
	Path       string `json:"path"`
	Content    string `json:"content"`
	StartLine  int    `json:"start_line"`
	EndLine    int    `json:"end_line"`
	TotalLines int    `json:"total_lines"`
	SizeBytes  int64  `json:"size_bytes"`
	SHA256     string `json:"sha256"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// FileEntry describes one workspace entry returned by ListFiles.
type FileEntry struct {
	Path      string `json:"path"`
	IsDir     bool   `json:"is_dir"`
	SizeBytes int64  `json:"size_bytes"`
}

// FileListResult returns listed entries under the workspace.
type FileListResult struct {
	Entries   []FileEntry `json:"entries"`
	Truncated bool        `json:"truncated,omitempty"`
}

// FileWriteResult reports written workspace file metadata.
type FileWriteResult struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

// TextEdit defines one exact localized replacement inside a workspace file.
type TextEdit struct {
	OldText string `json:"old_text"`
	NewText string `json:"new_text"`
}

// FileEditResult reports updated workspace file metadata after localized edits.
type FileEditResult struct {
	Path         string `json:"path"`
	SizeBytes    int64  `json:"size_bytes"`
	SHA256       string `json:"sha256"`
	EditsApplied int    `json:"edits_applied"`
}

// FileImportResult confirms an asset imported from RustFS into the sandbox.
type FileImportResult struct {
	AssetID   uuid.UUID `json:"asset_id"`
	Path      string    `json:"path"`
	SizeBytes int64     `json:"size_bytes"`
	SHA256    string    `json:"sha256"`
}

// FileExportResult confirms a sandbox file uploaded into RustFS and verified as a media asset.
type FileExportResult struct {
	AssetID     uuid.UUID `json:"asset_id"`
	Filename    string    `json:"filename"`
	SourcePath  string    `json:"source_path"`
	SizeBytes   int64     `json:"size_bytes"`
	SHA256      string    `json:"sha256"`
	ContentType string    `json:"content_type"`
}
