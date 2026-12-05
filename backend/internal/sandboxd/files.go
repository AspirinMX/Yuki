package sandboxd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const (
	defaultReadMaxBytes   = 64 * 1024
	maxWriteFileBytes     = 10 * 1024 * 1024 // 10 MB direct text write limit
	defaultTransferMax    = 100 * 1024 * 1024
	maxImportBytes        = 2 * 1024 * 1024 * 1024
	ImportTimeout         = 12 * time.Minute
	defaultListMaxEntries = 200
)

var ignoredDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"__pycache__":  true,
	".venv":        true,
}

// FileManager executes safe, workspace-confined file operations and zero-secret Presigned URL transfers.
type FileManager struct {
	workspaceRoot string
	httpClient    *http.Client
}

// NewFileManager constructs a FileManager rooted at workspaceRoot.
func NewFileManager(workspaceRoot string) *FileManager {
	return &FileManager{
		workspaceRoot: workspaceRoot,
		httpClient:    &http.Client{Timeout: 5 * time.Minute},
	}
}

// ReadFile reads UTF-8 text from a workspace file with optional 1-based inclusive line range.
func (f *FileManager) ReadFile(req ReadFileRequest) (ReadFileResponse, error) {
	resolved, err := ResolveSafePath(f.workspaceRoot, req.Path)
	if err != nil {
		return ReadFileResponse{}, err
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return ReadFileResponse{}, err
	}
	sum := sha256Hex(data)

	// Guard against dumping raw binary blobs into LLM context.
	sampleLen := min(len(data), 8192)
	if bytes.IndexByte(data[:sampleLen], 0) >= 0 {
		return ReadFileResponse{}, fmt.Errorf("file %q appears to be binary; use sandbox_file_export or inspect with shell tools", req.Path)
	}

	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	totalLines := len(lines)
	start := req.StartLine
	if start <= 0 {
		start = 1
	}
	end := req.EndLine
	if end <= 0 || end > totalLines {
		end = totalLines
	}
	if start > totalLines {
		start = totalLines
	}
	if end < start {
		end = start
	}

	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultReadMaxBytes
	}

	selected := strings.Join(lines[start-1:end], "\n")
	truncated := false
	if len(selected) > maxBytes {
		selected = selected[:maxBytes]
		truncated = true
	}

	return ReadFileResponse{
		Path:       relPathOrOriginal(f.workspaceRoot, resolved),
		Content:    selected,
		StartLine:  start,
		EndLine:    end,
		TotalLines: totalLines,
		SizeBytes:  int64(len(data)),
		SHA256:     sum,
		Truncated:  truncated,
	}, nil
}

// ListFiles lists directory contents under the workspace, skipping heavy vendor directories.
func (f *FileManager) ListFiles(req ListFilesRequest) (ListFilesResponse, error) {
	base, err := ResolveSafePath(f.workspaceRoot, req.Path)
	if err != nil {
		return ListFilesResponse{}, err
	}
	maxEntries := req.MaxEntries
	if maxEntries <= 0 {
		maxEntries = defaultListMaxEntries
	}

	entries := make([]FileEntry, 0, min(maxEntries, 64))
	truncated := false

	err = filepath.WalkDir(base, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == base {
			return nil
		}
		if d.IsDir() && ignoredDirs[d.Name()] {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(f.workspaceRoot, path)
		if req.Glob != "" {
			matched, _ := filepath.Match(req.Glob, d.Name())
			matchedRel, _ := filepath.Match(req.Glob, rel)
			if !matched && !matchedRel {
				return nil
			}
		}
		if len(entries) >= maxEntries {
			truncated = true
			return fs.SkipAll
		}
		var sz int64
		if info, err := d.Info(); err == nil {
			sz = info.Size()
		}
		entries = append(entries, FileEntry{
			Path:      filepath.ToSlash(rel),
			IsDir:     d.IsDir(),
			SizeBytes: sz,
		})
		return nil
	})
	if err != nil {
		return ListFilesResponse{}, err
	}
	return ListFilesResponse{Entries: entries, Truncated: truncated}, nil
}

// WriteFile atomically creates or overwrites a file within the workspace.
func (f *FileManager) WriteFile(req WriteFileRequest) (WriteFileResponse, error) {
	if strings.TrimSpace(req.Path) == "" {
		return WriteFileResponse{}, fmt.Errorf("path is required")
	}
	if len(req.Content) > maxWriteFileBytes {
		return WriteFileResponse{}, fmt.Errorf("content exceeds max direct write size (%d bytes)", maxWriteFileBytes)
	}
	resolved, err := ResolveSafePath(f.workspaceRoot, req.Path)
	if err != nil {
		return WriteFileResponse{}, err
	}
	data := []byte(req.Content)
	if err := atomicWriteFile(resolved, data); err != nil {
		return WriteFileResponse{}, err
	}
	return WriteFileResponse{
		Path:      relPathOrOriginal(f.workspaceRoot, resolved),
		SizeBytes: int64(len(data)),
		SHA256:    sha256Hex(data),
	}, nil
}

// EditFile applies exact localized edits with unique-match validation and optional SHA-256 optimistic locking.
func (f *FileManager) EditFile(req EditFileRequest) (EditFileResponse, error) {
	if len(req.Edits) == 0 {
		return EditFileResponse{}, fmt.Errorf("at least one edit is required")
	}
	resolved, err := ResolveSafePath(f.workspaceRoot, req.Path)
	if err != nil {
		return EditFileResponse{}, err
	}
	raw, err := os.ReadFile(resolved)
	if err != nil {
		return EditFileResponse{}, err
	}
	curSHA := sha256Hex(raw)
	if want := strings.ToLower(strings.TrimSpace(req.ExpectedSHA256)); want != "" && want != curSHA {
		return EditFileResponse{}, fmt.Errorf("file modified concurrently: expected sha256 %s, got %s", want, curSHA)
	}

	content := string(raw)
	for i, ed := range req.Edits {
		if ed.OldText == "" {
			return EditFileResponse{}, fmt.Errorf("edit[%d]: old_text cannot be empty", i)
		}
		cnt := strings.Count(content, ed.OldText)
		if cnt == 0 {
			return EditFileResponse{}, fmt.Errorf("edit[%d]: old_text not found in %q", i, req.Path)
		}
		if cnt > 1 {
			return EditFileResponse{}, fmt.Errorf("edit[%d]: old_text matched %d times in %q (must be unique; include more surrounding context)", i, cnt, req.Path)
		}
		content = strings.Replace(content, ed.OldText, ed.NewText, 1)
	}

	updated := []byte(content)
	if err := atomicWriteFile(resolved, updated); err != nil {
		return EditFileResponse{}, err
	}
	return EditFileResponse{
		Path:         relPathOrOriginal(f.workspaceRoot, resolved),
		SizeBytes:    int64(len(updated)),
		SHA256:       sha256Hex(updated),
		EditsApplied: len(req.Edits),
	}, nil
}

// ImportFile downloads an object from a backend-signed short-lived RustFS Presigned GET URL
// and verifies size + optional SHA-256 before atomically moving it into the workspace.
func (f *FileManager) ImportFile(ctx context.Context, req ImportFileRequest) (ImportFileResponse, error) {
	if strings.TrimSpace(req.DownloadURL) == "" || strings.TrimSpace(req.TargetPath) == "" {
		return ImportFileResponse{}, fmt.Errorf("download_url and target_path are required")
	}
	resolved, err := ResolveSafePath(f.workspaceRoot, req.TargetPath)
	if err != nil {
		return ImportFileResponse{}, err
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultTransferMax
	}
	maxBytes = min(maxBytes, maxImportBytes)
	if req.ExpectedSize != nil {
		if *req.ExpectedSize < 0 || *req.ExpectedSize > maxImportBytes {
			return ImportFileResponse{}, fmt.Errorf("expected_size exceeds import limits")
		}
		maxBytes = *req.ExpectedSize
	}

	ctx, cancel := context.WithTimeout(ctx, ImportTimeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.DownloadURL, nil)
	if err != nil {
		return ImportFileResponse{}, fmt.Errorf("build import request: %w", err)
	}
	// Preserve the stored bytes even when the object has a Content-Encoding header.
	httpReq.Header.Set("Accept-Encoding", "identity")
	importClient := *f.httpClient
	importClient.Timeout = ImportTimeout
	resp, err := importClient.Do(httpReq)
	if err != nil {
		return ImportFileResponse{}, fmt.Errorf("download from presigned url: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ImportFileResponse{}, fmt.Errorf("presigned download failed with status %d", resp.StatusCode)
	}

	if resp.ContentLength > maxBytes || (req.ExpectedSize != nil && resp.ContentLength >= 0 && resp.ContentLength != *req.ExpectedSize) {
		return ImportFileResponse{}, fmt.Errorf("presigned download size does not match import limits")
	}
	if err := os.MkdirAll(filepath.Dir(resolved), 0o755); err != nil {
		return ImportFileResponse{}, err
	}
	tmpFile, err := os.CreateTemp(filepath.Dir(resolved), ".yuki-import-*")
	if err != nil {
		return ImportFileResponse{}, err
	}
	tmpName := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, maxBytes+1)
	written, err := io.Copy(io.MultiWriter(tmpFile, hasher), limited)
	if err != nil {
		_ = tmpFile.Close()
		return ImportFileResponse{}, fmt.Errorf("stream import bytes: %w", err)
	}
	if written > maxBytes {
		_ = tmpFile.Close()
		return ImportFileResponse{}, fmt.Errorf("imported file exceeds max_bytes limit (%d)", maxBytes)
	}
	if req.ExpectedSize != nil && written != *req.ExpectedSize {
		_ = tmpFile.Close()
		return ImportFileResponse{}, fmt.Errorf("imported file size differs from expected size")
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return ImportFileResponse{}, err
	}
	if err := tmpFile.Close(); err != nil {
		return ImportFileResponse{}, err
	}
	// os.CreateTemp creates 0600 files owned by sandboxd. The workspace shell runs
	// as a different UID, so make imported assets readable after the atomic rename.
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return ImportFileResponse{}, err
	}

	digest := hex.EncodeToString(hasher.Sum(nil))
	if want := strings.ToLower(strings.TrimSpace(req.ExpectedSHA256)); want != "" && want != digest {
		return ImportFileResponse{}, fmt.Errorf("sha256 mismatch: expected %s, got %s", want, digest)
	}

	if err := os.Rename(tmpName, resolved); err != nil {
		return ImportFileResponse{}, err
	}
	cleanup = false

	return ImportFileResponse{
		Path:      relPathOrOriginal(f.workspaceRoot, resolved),
		SizeBytes: written,
		SHA256:    digest,
	}, nil
}

// ExportFile streams a workspace file directly to a backend-signed RustFS Presigned PUT URL.
func (f *FileManager) ExportFile(ctx context.Context, req ExportFileRequest) (ExportFileResponse, error) {
	if strings.TrimSpace(req.SourcePath) == "" || strings.TrimSpace(req.UploadURL) == "" {
		return ExportFileResponse{}, fmt.Errorf("source_path and upload_url are required")
	}
	resolved, err := ResolveSafePath(f.workspaceRoot, req.SourcePath)
	if err != nil {
		return ExportFileResponse{}, err
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultTransferMax
	}

	root, err := os.OpenRoot(f.workspaceRoot)
	if err != nil {
		return ExportFileResponse{}, err
	}
	defer root.Close()
	sourcePath := relPathOrOriginal(f.workspaceRoot, resolved)
	// Keep the open confined to /workspace even if a concurrent process changes the path.
	file, err := root.OpenFile(sourcePath, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return ExportFileResponse{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return ExportFileResponse{}, err
	}
	if !info.Mode().IsRegular() {
		return ExportFileResponse{}, fmt.Errorf("can only export regular files")
	}
	if info.Size() > maxBytes {
		return ExportFileResponse{}, fmt.Errorf("file exceeds max export size (%d bytes)", maxBytes)
	}

	content := io.NewSectionReader(file, 0, info.Size())
	headBuf := make([]byte, 512)
	headN, _ := content.ReadAt(headBuf, 0)
	hasher := sha256.New()
	if _, err := io.Copy(hasher, content); err != nil {
		return ExportFileResponse{}, err
	}
	digest := hex.EncodeToString(hasher.Sum(nil))
	if _, err := content.Seek(0, io.SeekStart); err != nil {
		return ExportFileResponse{}, err
	}

	ct := strings.TrimSpace(req.ContentType)
	if ct == "" {
		ct = http.DetectContentType(headBuf[:headN])
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPut, req.UploadURL, content)
	if err != nil {
		return ExportFileResponse{}, fmt.Errorf("build export put request: %w", err)
	}
	httpReq.ContentLength = info.Size()
	httpReq.Header.Set("Content-Type", ct)

	resp, err := f.httpClient.Do(httpReq)
	if err != nil {
		return ExportFileResponse{}, fmt.Errorf("upload to presigned url: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return ExportFileResponse{}, fmt.Errorf("presigned upload failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	return ExportFileResponse{
		Path:        sourcePath,
		SizeBytes:   info.Size(),
		SHA256:      digest,
		ContentType: ct,
	}, nil
}

func atomicWriteFile(target string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".yuki-write-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func relPathOrOriginal(root, resolved string) string {
	absRoot, err := filepath.Abs(root)
	if err == nil {
		if evalRoot, e2 := filepath.EvalSymlinks(absRoot); e2 == nil {
			absRoot = evalRoot
		}
		if rel, err := filepath.Rel(absRoot, resolved); err == nil {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(resolved)
}
