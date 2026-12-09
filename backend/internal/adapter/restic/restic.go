// Package restic adapts the restic CLI to the desktop backup port. The
// repository is encrypted by restic; Yuki only stores the per-user wrapped DEK
// and a snapshot manifest.
package restic

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/desktop"
)

// Config configures the RustFS-backed restic repository.
type Config struct {
	Binary    string
	Endpoint  string
	Bucket    string
	AccessKey string
	SecretKey string
	Region    string
	Prefix    string
	CacheDir  string
	Timeout   time.Duration
}

// Manager implements desktop.BackupManager with the restic CLI.
type Manager struct {
	cfg Config
}

// New constructs a restic backup manager.
func New(cfg Config) *Manager {
	if cfg.Binary == "" {
		cfg.Binary = "restic"
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	if cfg.Prefix == "" {
		cfg.Prefix = "desktop-backups"
	}
	if cfg.CacheDir == "" {
		cfg.CacheDir = filepath.Join(os.TempDir(), "yuki-restic-cache")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Minute
	}
	return &Manager{cfg: cfg}
}

func (m *Manager) repository(userID uuid.UUID) string {
	endpoint := strings.TrimRight(strings.TrimSpace(m.cfg.Endpoint), "/")
	return "s3:" + endpoint + "/" + strings.Trim(m.cfg.Bucket, "/") + "/" + strings.Trim(m.cfg.Prefix, "/") + "/" + userID.String()
}

func (m *Manager) env(password string) []string {
	return append(os.Environ(),
		"RESTIC_PASSWORD="+password,
		"AWS_ACCESS_KEY_ID="+m.cfg.AccessKey,
		"AWS_SECRET_ACCESS_KEY="+m.cfg.SecretKey,
		"AWS_DEFAULT_REGION="+m.cfg.Region,
		"RESTIC_CACHE_DIR="+m.cfg.CacheDir,
	)
}

// Backup streams a home archive into a new restic snapshot.
func (m *Manager) Backup(ctx context.Context, userID uuid.UUID, password string, data io.Reader) (desktop.BackupResult, error) {
	if err := os.MkdirAll(m.cfg.CacheDir, 0o700); err != nil {
		return desktop.BackupResult{}, err
	}
	repo := m.repository(userID)
	if err := m.ensureRepo(ctx, repo, password); err != nil {
		return desktop.BackupResult{}, err
	}
	args := []string{"-r", repo, "backup", "--stdin", "--stdin-filename", "yuki-home.tar.gz", "--json"}
	cmd := exec.CommandContext(ctx, m.cfg.Binary, args...)
	cmd.Env = m.env(password)
	cmd.Stdin = data
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return desktop.BackupResult{}, fmt.Errorf("restic backup: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var snapshotID string
	var size int64
	sc := bufio.NewScanner(&stdout)
	for sc.Scan() {
		var line struct {
			MessageType         string `json:"message_type"`
			SnapshotID          string `json:"snapshot_id"`
			TotalBytesProcessed int64  `json:"total_bytes_processed"`
			DataAdded           int64  `json:"data_added"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		if line.SnapshotID != "" {
			snapshotID = line.SnapshotID
		}
		if line.TotalBytesProcessed > 0 {
			size = line.TotalBytesProcessed
		} else if line.DataAdded > 0 {
			size += line.DataAdded
		}
	}
	if snapshotID == "" {
		return desktop.BackupResult{}, fmt.Errorf("restic backup did not report a snapshot id: %s", strings.TrimSpace(stdout.String()))
	}
	return desktop.BackupResult{SnapshotID: snapshotID, SizeBytes: size}, nil
}

// Restore returns the latest home archive as a stream.
func (m *Manager) Restore(ctx context.Context, userID uuid.UUID, password string) (io.ReadCloser, error) {
	repo := m.repository(userID)
	cmd := exec.CommandContext(ctx, m.cfg.Binary, "-r", repo, "dump", "latest", "yuki-home.tar.gz")
	cmd.Env = m.env(password)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &commandReader{ReadCloser: stdout, cmd: cmd, stderr: &stderr}, nil
}

// Verify checks repository integrity and that the snapshot exists.
func (m *Manager) Verify(ctx context.Context, userID uuid.UUID, password, snapshotID string) error {
	repo := m.repository(userID)
	if snapshotID != "" {
		cmd := exec.CommandContext(ctx, m.cfg.Binary, "-r", repo, "snapshots", snapshotID, "--json")
		cmd.Env = m.env(password)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("restic snapshot %s: %w: %s", snapshotID, err, strings.TrimSpace(stderr.String()))
		}
	}
	cmd := exec.CommandContext(ctx, m.cfg.Binary, "-r", repo, "check", "--read-data-subset=1%")
	cmd.Env = m.env(password)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("restic check: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (m *Manager) ensureRepo(ctx context.Context, repo, password string) error {
	cmd := exec.CommandContext(ctx, m.cfg.Binary, "-r", repo, "snapshots", "--json")
	cmd.Env = m.env(password)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if runErr == nil {
		return nil
	}
	msg := strings.ToLower(stderr.String())
	if !strings.Contains(msg, "does not exist") && !strings.Contains(msg, "unable to open config") && !strings.Contains(msg, "is there a repository") {
		return fmt.Errorf("restic repository check: %w: %s", runErr, strings.TrimSpace(stderr.String()))
	}
	init := exec.CommandContext(ctx, m.cfg.Binary, "-r", repo, "init")
	init.Env = m.env(password)
	var initErr bytes.Buffer
	init.Stderr = &initErr
	if err := init.Run(); err != nil {
		return fmt.Errorf("restic init: %w: %s", err, strings.TrimSpace(initErr.String()))
	}
	return nil
}

type commandReader struct {
	io.ReadCloser
	cmd    *exec.Cmd
	stderr *bytes.Buffer
}

func (r *commandReader) Close() error {
	err := r.ReadCloser.Close()
	waitErr := r.cmd.Wait()
	if waitErr != nil {
		return fmt.Errorf("restic dump: %w: %s", waitErr, strings.TrimSpace(r.stderr.String()))
	}
	return err
}
