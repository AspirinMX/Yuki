package clickhouse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	ch "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
)

// Config holds ClickHouse native TCP connection settings.
type Config struct {
	Addr        string
	Database    string
	Username    string
	Password    string
	DialTimeout time.Duration
}

// Sink persists batches of audit events into ClickHouse yuki_audit.audit_logs and
// yuki_audit.llm_request_logs using the official clickhouse-go/v2 native driver with ZSTD compression.
type Sink struct {
	conn     driver.Conn
	database string
}

// Open connects to ClickHouse using clickhouse-go/v2 native protocol and ZSTD compression.
func Open(ctx context.Context, cfg Config) (*Sink, error) {
	if strings.TrimSpace(cfg.Addr) == "" {
		return nil, fmt.Errorf("clickhouse addr is required")
	}
	if strings.TrimSpace(cfg.Database) == "" {
		cfg.Database = "yuki_audit"
	}
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 5 * time.Second
	}

	conn, err := ch.Open(&ch.Options{
		Addr: []string{cfg.Addr},
		Auth: ch.Auth{
			Database: cfg.Database,
			Username: cfg.Username,
			Password: cfg.Password,
		},
		Compression: &ch.Compression{
			Method: ch.CompressionZSTD,
		},
		DialTimeout:     cfg.DialTimeout,
		MaxOpenConns:    10,
		MaxIdleConns:    5,
		ConnMaxLifetime: 30 * time.Minute,
	})
	if err != nil {
		return nil, fmt.Errorf("open clickhouse native conn: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, cfg.DialTimeout)
	defer cancel()
	if err := conn.Ping(pingCtx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ping clickhouse: %w", err)
	}

	return &Sink{conn: conn, database: cfg.Database}, nil
}

// Ping verifies ClickHouse availability.
func (s *Sink) Ping(ctx context.Context) error {
	if s == nil || s.conn == nil {
		return fmt.Errorf("clickhouse sink not initialized")
	}
	return s.conn.Ping(ctx)
}

// Close closes the underlying ClickHouse connection pool.
func (s *Sink) Close() error {
	if s != nil && s.conn != nil {
		return s.conn.Close()
	}
	return nil
}

// EnsureSchema idempotently ensures the audit_logs and llm_request_logs MergeTree tables exist.
func (s *Sink) EnsureSchema(ctx context.Context) error {
	if s == nil || s.conn == nil {
		return fmt.Errorf("clickhouse sink not initialized")
	}
	stmts := []string{
		fmt.Sprintf(`CREATE DATABASE IF NOT EXISTS %s`, s.database),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.audit_logs (
			event_id        UUID,
			ts              DateTime64(3, 'UTC'),
			category        LowCardinality(String),
			action          LowCardinality(String),
			severity        LowCardinality(String),
			outcome         LowCardinality(String),
			actor_type      LowCardinality(String),
			actor_id        String,
			target_user_id  String,
			assistant_id    String,
			run_id          String,
			sandbox_id      String,
			resource_type   LowCardinality(String),
			resource_id     String,
			request_id      String,
			trace_id        String,
			ip              String,
			user_agent      String CODEC(ZSTD(3)),
			payload_ref     String,
			payload_sha256  String,
			payload_bytes   Int64,
			metadata_json   String CODEC(ZSTD(3))
		) ENGINE = MergeTree
		PARTITION BY toYYYYMM(ts)
		ORDER BY (category, actor_id, ts, event_id)
		TTL toDateTime(ts) + INTERVAL 90 DAY DELETE`, s.database),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s.llm_request_logs (
			event_id           UUID,
			ts                 DateTime64(3, 'UTC'),
			user_id            String,
			assistant_id       String,
			run_id             String,
			step_no            Int32,
			model              LowCardinality(String),
			reasoning_effort   LowCardinality(String),
			prompt_cache_key   String,
			status_code        Int32,
			latency_ms         Int64,
			input_tokens       Int32,
			cached_tokens      Int32,
			output_tokens      Int32,
			reasoning_tokens   Int32,
			redacted_base64_n  Int32,
			payload_rustfs_key String,
			payload_sha256     String,
			payload_bytes      Int64,
			error_message      String CODEC(ZSTD(3))
		) ENGINE = MergeTree
		PARTITION BY toYYYYMM(ts)
		ORDER BY (user_id, model, ts, event_id)
		TTL toDateTime(ts) + INTERVAL 90 DAY DELETE`, s.database),
	}
	for _, q := range stmts {
		if err := s.conn.Exec(ctx, q); err != nil {
			return fmt.Errorf("ensure clickhouse schema: %w", err)
		}
	}
	return nil
}

// AuditLogRow is the strongly typed row representation inserted into yuki_audit.audit_logs.
type AuditLogRow struct {
	EventID       string
	Timestamp     time.Time
	Category      string
	Action        string
	Severity      string
	Outcome       string
	ActorType     string
	ActorID       string
	TargetUserID  string
	AssistantID   string
	RunID         string
	SandboxID     string
	ResourceType  string
	ResourceID    string
	RequestID     string
	TraceID       string
	IP            string
	UserAgent     string
	PayloadRef    string
	PayloadSHA256 string
	PayloadBytes  int64
	MetadataJSON  string
}

// LLMRequestRow is the strongly typed row representation inserted into yuki_audit.llm_request_logs.
type LLMRequestRow struct {
	EventUUID        uuid.UUID
	EventID          string
	Timestamp        time.Time
	UserID           string
	AssistantID      string
	RunID            string
	StepNo           int32
	Model            string
	ReasoningEffort  string
	PromptCacheKey   string
	StatusCode       int32
	LatencyMS        int64
	InputTokens      int32
	CachedTokens     int32
	OutputTokens     int32
	ReasoningTokens  int32
	RedactedBase64N  int32
	PayloadRustFSKey string
	PayloadSHA256    string
	PayloadBytes     int64
	ErrorMessage     string
}

// MapAuditLogRow projects a canonical audit.Event into a ClickHouse audit_logs row.
func MapAuditLogRow(ev audit.Event) AuditLogRow {
	meta := "{}"
	if len(ev.Metadata) > 0 {
		meta = string(ev.Metadata)
	}
	ts := ev.Timestamp.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	return AuditLogRow{
		EventID:       ev.ID.String(),
		Timestamp:     ts,
		Category:      ev.Category,
		Action:        ev.Action,
		Severity:      ev.Severity,
		Outcome:       ev.Outcome,
		ActorType:     ev.ActorType,
		ActorID:       ev.ActorID,
		TargetUserID:  ev.TargetUserID,
		AssistantID:   ev.AssistantID,
		RunID:         ev.RunID,
		SandboxID:     ev.SandboxID,
		ResourceType:  ev.ResourceType,
		ResourceID:    ev.ResourceID,
		RequestID:     ev.RequestID,
		TraceID:       ev.TraceID,
		IP:            ev.IP,
		UserAgent:     ev.UserAgent,
		PayloadRef:    ev.PayloadRef,
		PayloadSHA256: ev.PayloadSHA,
		PayloadBytes:  ev.PayloadBytes,
		MetadataJSON:  meta,
	}
}

// MapLLMRequestRow projects an llm_raw_request audit.Event into a ClickHouse llm_request_logs row.
func MapLLMRequestRow(ev audit.Event) (LLMRequestRow, bool) {
	if ev.Category != audit.CategoryLLMRawRequest {
		return LLMRequestRow{}, false
	}
	var meta audit.LLMRawAuditMeta
	if len(ev.Metadata) > 0 {
		_ = json.Unmarshal(ev.Metadata, &meta)
	}
	ts := ev.Timestamp.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	uid := meta.UserID
	if uid == "" {
		uid = ev.TargetUserID
	}
	aid := meta.AssistantID
	if aid == "" {
		aid = ev.AssistantID
	}
	rid := meta.RunID
	if rid == "" {
		rid = ev.RunID
	}
	model := meta.Model
	if model == "" {
		model = ev.ResourceID
	}
	return LLMRequestRow{
		EventUUID:        ev.ID,
		EventID:          ev.ID.String(),
		Timestamp:        ts,
		UserID:           uid,
		AssistantID:      aid,
		RunID:            rid,
		StepNo:           int32(meta.StepNo),
		Model:            model,
		ReasoningEffort:  meta.ReasoningEffort,
		PromptCacheKey:   meta.PromptCacheKey,
		StatusCode:       int32(meta.StatusCode),
		LatencyMS:        meta.LatencyMS,
		InputTokens:      int32(meta.InputTokens),
		CachedTokens:     int32(meta.CachedTokens),
		OutputTokens:     int32(meta.OutputTokens),
		ReasoningTokens:  int32(meta.ReasoningTokens),
		RedactedBase64N:  int32(meta.RedactedBase64N),
		PayloadRustFSKey: ev.PayloadRef,
		PayloadSHA256:    ev.PayloadSHA,
		PayloadBytes:     ev.PayloadBytes,
		ErrorMessage:     meta.ErrorMessage,
	}, true
}

// WriteBatch writes all events into audit_logs and projects llm_raw_request records into llm_request_logs.
func (s *Sink) WriteBatch(ctx context.Context, events []audit.Event) error {
	if s == nil || s.conn == nil || len(events) == 0 {
		return nil
	}

	auditBatch, err := s.conn.PrepareBatch(ctx, fmt.Sprintf(
		`INSERT INTO %s.audit_logs (
			event_id, ts, category, action, severity, outcome, actor_type, actor_id,
			target_user_id, assistant_id, run_id, sandbox_id, resource_type, resource_id,
			request_id, trace_id, ip, user_agent, payload_ref, payload_sha256, payload_bytes, metadata_json
		)`, s.database))
	if err != nil {
		return fmt.Errorf("prepare clickhouse audit_logs batch: %w", err)
	}

	llmRows := make([]LLMRequestRow, 0)
	for _, ev := range events {
		row := MapAuditLogRow(ev)
		if err := auditBatch.Append(
			ev.ID,
			row.Timestamp,
			row.Category,
			row.Action,
			row.Severity,
			row.Outcome,
			row.ActorType,
			row.ActorID,
			row.TargetUserID,
			row.AssistantID,
			row.RunID,
			row.SandboxID,
			row.ResourceType,
			row.ResourceID,
			row.RequestID,
			row.TraceID,
			row.IP,
			row.UserAgent,
			row.PayloadRef,
			row.PayloadSHA256,
			row.PayloadBytes,
			row.MetadataJSON,
		); err != nil {
			_ = auditBatch.Abort()
			return fmt.Errorf("append audit_logs row: %w", err)
		}
		if llmRow, ok := MapLLMRequestRow(ev); ok {
			llmRows = append(llmRows, llmRow)
		}
	}
	if err := auditBatch.Send(); err != nil {
		return fmt.Errorf("send clickhouse audit_logs batch: %w", err)
	}

	if len(llmRows) == 0 {
		return nil
	}

	llmBatch, err := s.conn.PrepareBatch(ctx, fmt.Sprintf(
		`INSERT INTO %s.llm_request_logs (
			event_id, ts, user_id, assistant_id, run_id, step_no, model, reasoning_effort,
			prompt_cache_key, status_code, latency_ms, input_tokens, cached_tokens,
			output_tokens, reasoning_tokens, redacted_base64_n, payload_rustfs_key,
			payload_sha256, payload_bytes, error_message
		)`, s.database))
	if err != nil {
		return fmt.Errorf("prepare clickhouse llm_request_logs batch: %w", err)
	}
	for _, r := range llmRows {
		if err := llmBatch.Append(
			r.EventUUID,
			r.Timestamp,
			r.UserID,
			r.AssistantID,
			r.RunID,
			r.StepNo,
			r.Model,
			r.ReasoningEffort,
			r.PromptCacheKey,
			r.StatusCode,
			r.LatencyMS,
			r.InputTokens,
			r.CachedTokens,
			r.OutputTokens,
			r.ReasoningTokens,
			r.RedactedBase64N,
			r.PayloadRustFSKey,
			r.PayloadSHA256,
			r.PayloadBytes,
			r.ErrorMessage,
		); err != nil {
			_ = llmBatch.Abort()
			return fmt.Errorf("append llm_request_logs row: %w", err)
		}
	}
	if err := llmBatch.Send(); err != nil {
		return fmt.Errorf("send clickhouse llm_request_logs batch: %w", err)
	}
	return nil
}

// MultiSink fans out WriteBatch to multiple audit.BatchSink destinations (e.g., ClickHouse + RustFS cold archive).
type MultiSink struct {
	sinks []audit.BatchSink
}

// NewMultiSink builds a fan-out audit.BatchSink ignoring nil entries.
func NewMultiSink(sinks ...audit.BatchSink) *MultiSink {
	out := make([]audit.BatchSink, 0, len(sinks))
	for _, s := range sinks {
		if s != nil {
			out = append(out, s)
		}
	}
	return &MultiSink{sinks: out}
}

// WriteBatch writes to every configured sink and aggregates any errors.
func (m *MultiSink) WriteBatch(ctx context.Context, events []audit.Event) error {
	if len(events) == 0 || len(m.sinks) == 0 {
		return nil
	}
	var errs []error
	for _, s := range m.sinks {
		if err := s.WriteBatch(ctx, events); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
