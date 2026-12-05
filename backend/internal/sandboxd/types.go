package sandboxd

// OpenShellRequest creates a new persistent reusable PTY shell session.
type OpenShellRequest struct {
	Cwd string            `json:"cwd,omitempty"`
	Env map[string]string `json:"env,omitempty"`
}

// OpenShellResponse returns the newly opened shell session handle.
type OpenShellResponse struct {
	SessionID string `json:"session_id"`
	Cwd       string `json:"cwd"`
	State     string `json:"state"`
}

// ExecShellRequest runs a command inside an existing persistent shell session.
type ExecShellRequest struct {
	Command   string `json:"command"`
	Mode      string `json:"mode,omitempty"`       // "sync" (default) | "async"
	TimeoutMS int    `json:"timeout_ms,omitempty"` // sync wait timeout before auto-downgrading to async
}

// ExecShellResponse reports either immediate completion or running async handle.
type ExecShellResponse struct {
	SessionID  string `json:"session_id"`
	ExecID     string `json:"exec_id"`
	Status     string `json:"status"` // "completed" | "running"
	ExitCode   *int   `json:"exit_code,omitempty"`
	Cwd        string `json:"cwd"`
	Output     string `json:"output"`
	NextOffset int64  `json:"next_offset"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// PollShellRequest long-polls incremental output and status of a shell session.
type PollShellRequest struct {
	Offset   int64 `json:"offset,omitempty"`
	WaitMS   int   `json:"wait_ms,omitempty"`
	MaxBytes int   `json:"max_bytes,omitempty"`
}

// PollShellResponse returns new output bytes since offset and current session execution status.
type PollShellResponse struct {
	SessionID  string `json:"session_id"`
	ExecID     string `json:"exec_id,omitempty"`
	Status     string `json:"status"` // "idle" | "running" | "completed" | "closed"
	ExitCode   *int   `json:"exit_code,omitempty"`
	Cwd        string `json:"cwd"`
	Output     string `json:"output"`
	NextOffset int64  `json:"next_offset"`
	EOF        bool   `json:"eof"`
}

// InteractShellRequest sends stdin bytes, a POSIX signal to the session process group, or closes the session.
type InteractShellRequest struct {
	Input  string `json:"input,omitempty"`
	Signal string `json:"signal,omitempty"` // "SIGINT" | "SIGTERM" | "SIGKILL"
	Close  bool   `json:"close,omitempty"`
}

// ReadFileRequest reads UTF-8 text from a workspace file with optional 1-based line range.
type ReadFileRequest struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line,omitempty"`
	EndLine   int    `json:"end_line,omitempty"`
	MaxBytes  int    `json:"max_bytes,omitempty"`
}

// ReadFileResponse returns the requested file slice plus full-file SHA-256 for optimistic locking.
type ReadFileResponse struct {
	Path       string `json:"path"`
	Content    string `json:"content"`
	StartLine  int    `json:"start_line"`
	EndLine    int    `json:"end_line"`
	TotalLines int    `json:"total_lines"`
	SizeBytes  int64  `json:"size_bytes"`
	SHA256     string `json:"sha256"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// ListFilesRequest lists directory entries under the sandbox workspace.
type ListFilesRequest struct {
	Path       string `json:"path,omitempty"`
	Glob       string `json:"glob,omitempty"`
	MaxEntries int    `json:"max_entries,omitempty"`
}

// FileEntry describes one workspace directory entry.
type FileEntry struct {
	Path      string `json:"path"`
	IsDir     bool   `json:"is_dir"`
	SizeBytes int64  `json:"size_bytes"`
}

// ListFilesResponse returns matching workspace file entries.
type ListFilesResponse struct {
	Entries   []FileEntry `json:"entries"`
	Truncated bool        `json:"truncated,omitempty"`
}

// WriteFileRequest creates or atomically overwrites a workspace file.
type WriteFileRequest struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// WriteFileResponse reports the written file metadata.
type WriteFileResponse struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

// TextEdit defines one exact unique search-and-replace patch inside a file.
type TextEdit struct {
	OldText string `json:"old_text"`
	NewText string `json:"new_text"`
}

// EditFileRequest applies exact localized edits with optional SHA-256 optimistic concurrency check.
type EditFileRequest struct {
	Path           string     `json:"path"`
	Edits          []TextEdit `json:"edits"`
	ExpectedSHA256 string     `json:"expected_sha256,omitempty"`
}

// EditFileResponse reports the updated file metadata after edits succeed.
type EditFileResponse struct {
	Path         string `json:"path"`
	SizeBytes    int64  `json:"size_bytes"`
	SHA256       string `json:"sha256"`
	EditsApplied int    `json:"edits_applied"`
}

// ImportFileRequest streams a file from a short-lived RustFS Presigned GET URL into the workspace.
type ImportFileRequest struct {
	DownloadURL    string `json:"download_url"`
	TargetPath     string `json:"target_path"`
	ExpectedSHA256 string `json:"expected_sha256,omitempty"`
	MaxBytes       int64  `json:"max_bytes,omitempty"`
	ExpectedSize   *int64 `json:"expected_size,omitempty"`
}

// ImportFileResponse confirms imported workspace file metadata.
type ImportFileResponse struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

// ExportFileRequest streams a workspace file to a short-lived RustFS Presigned PUT URL.
type ExportFileRequest struct {
	SourcePath  string `json:"source_path"`
	UploadURL   string `json:"upload_url"`
	ContentType string `json:"content_type,omitempty"`
	MaxBytes    int64  `json:"max_bytes,omitempty"`
}

// ExportFileResponse reports uploaded object metadata for backend HeadObject verification.
type ExportFileResponse struct {
	Path        string `json:"path"`
	SizeBytes   int64  `json:"size_bytes"`
	SHA256      string `json:"sha256"`
	ContentType string `json:"content_type"`
}
