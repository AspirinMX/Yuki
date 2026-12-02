package rustfs

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
)

// ObjectPutter is the narrow storage contract used by AuditArchiveSink (implemented by *Store).
type ObjectPutter interface {
	PutObject(ctx context.Context, key, contentType string, data []byte) error
}

// PutGzipJSON implements audit.RawPayloadStore on *Store, gzip-compressing sanitized JSON
// payloads (such as Base64-stripped raw LLM requests) and returning compressed byte size and
// deterministic SHA-256 hex digest of the raw sanitized JSON.
func (s *Store) PutGzipJSON(ctx context.Context, key string, rawJSON []byte) (int64, string, error) {
	return putGzipJSON(ctx, s, key, rawJSON)
}

func putGzipJSON(ctx context.Context, putter ObjectPutter, key string, rawJSON []byte) (int64, string, error) {
	if putter == nil {
		return 0, "", fmt.Errorf("rustfs object putter not configured")
	}
	sha := crypto.SHA256Hex(rawJSON)
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(rawJSON); err != nil {
		_ = gz.Close()
		return 0, "", fmt.Errorf("gzip audit payload: %w", err)
	}
	if err := gz.Close(); err != nil {
		return 0, "", fmt.Errorf("close gzip audit payload: %w", err)
	}
	data := buf.Bytes()
	if err := putter.PutObject(ctx, key, "application/gzip", data); err != nil {
		return 0, "", err
	}
	return int64(len(data)), sha, nil
}

// AuditArchiveSink implements audit.BatchSink by writing batches of audit events as
// date-partitioned gzipped JSONL files into RustFS for 365-day cold compliance storage.
type AuditArchiveSink struct {
	putter  ObjectPutter
	prefix  string
	nowFunc func() time.Time
}

// NewAuditArchiveSink creates a RustFS gzipped JSONL cold archive sink.
func NewAuditArchiveSink(putter ObjectPutter, prefix string) *AuditArchiveSink {
	p := strings.Trim(strings.TrimSpace(prefix), "/")
	if p == "" {
		p = "audit/archive"
	}
	return &AuditArchiveSink{
		putter:  putter,
		prefix:  p,
		nowFunc: time.Now,
	}
}

// PutGzipJSON also exposes audit.RawPayloadStore via the underlying putter for testing/reuse.
func (a *AuditArchiveSink) PutGzipJSON(ctx context.Context, key string, rawJSON []byte) (int64, string, error) {
	return putGzipJSON(ctx, a.putter, key, rawJSON)
}

// WriteBatch archives a batch of audit.Events as a single gzipped JSONL object in RustFS.
func (a *AuditArchiveSink) WriteBatch(ctx context.Context, events []audit.Event) error {
	if a == nil || a.putter == nil || len(events) == 0 {
		return nil
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	for _, ev := range events {
		line, err := json.Marshal(ev)
		if err != nil {
			_ = gz.Close()
			return fmt.Errorf("marshal audit jsonl line: %w", err)
		}
		if _, err := gz.Write(line); err != nil {
			_ = gz.Close()
			return fmt.Errorf("write gzip jsonl line: %w", err)
		}
		if _, err := gz.Write([]byte{'\n'}); err != nil {
			_ = gz.Close()
			return fmt.Errorf("write gzip jsonl newline: %w", err)
		}
	}
	if err := gz.Close(); err != nil {
		return fmt.Errorf("finalize gzip jsonl archive: %w", err)
	}

	now := a.nowFunc().UTC()
	key := fmt.Sprintf("%s/%04d/%02d/%02d/part-%d-%s.jsonl.gz",
		a.prefix, now.Year(), int(now.Month()), now.Day(), now.UnixNano(), id.New().String()[:8])
	return a.putter.PutObject(ctx, key, "application/gzip", buf.Bytes())
}
