package codeexec

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

const (
	DefaultTimeout = 30 * time.Second
	MaxTimeout     = 30 * time.Second
	MaxCodeBytes   = 128 * 1024
)

// Request is one JavaScript execution request.
type Request struct {
	RequestID   string
	UserID      string
	AssistantID string
	Description string
	Code        string
	Timeout     time.Duration
}

// Result is the outcome returned by the JavaScript worker.
type Result struct {
	OK             bool     `json:"ok"`
	ResultJSON     string   `json:"result_json"`
	Logs           []string `json:"logs,omitempty"`
	Error          string   `json:"error,omitempty"`
	TimedOut       bool     `json:"timed_out,omitempty"`
	MemoryExceeded bool     `json:"memory_exceeded,omitempty"`
	DurationMS     uint64   `json:"duration_ms"`
}

// Executor runs code in the external JS worker.
type Executor interface {
	Execute(ctx context.Context, in Request) (Result, error)
}

const (
	MaxProgramCalls       = 64
	MaxToolResultBytes    = 256 * 1024
	MaxProgramResultBytes = 2 * 1024 * 1024
)

// Program gives a single execution its host-authorized tool bindings.
type Program struct {
	// Tools maps each permitted name to whether it can run concurrently with other reads.
	Tools map[string]bool
	Call  func(ctx context.Context, index uint32, name string, args json.RawMessage) (json.RawMessage, error)
}

type ProgramExecutor interface {
	ExecuteProgram(ctx context.Context, in Request, program Program) (Result, error)
}

// AuditRecorder records high-volume code execution telemetry.
type AuditRecorder interface {
	RecordHighVolume(ctx context.Context, event audit.Event) error
}

// Service validates code execution requests and records an audit trail.
type Service struct {
	executor       Executor
	audit          AuditRecorder
	defaultTimeout time.Duration
	maxCodeBytes   int
	now            func() time.Time
}

func NewService(executor Executor) *Service {
	return &Service{
		executor:       executor,
		defaultTimeout: DefaultTimeout,
		maxCodeBytes:   MaxCodeBytes,
		now:            time.Now,
	}
}

func (s *Service) WithAudit(recorder AuditRecorder) *Service {
	s.audit = recorder
	return s
}

// WithDefaultTimeout overrides the execution timeout used when a tool call does
// not provide one.
func (s *Service) WithDefaultTimeout(timeout time.Duration) *Service {
	if timeout > 0 && timeout <= MaxTimeout {
		s.defaultTimeout = timeout
	}
	return s
}

// WithMaxCodeBytes overrides the accepted source size.
func (s *Service) WithMaxCodeBytes(limit int) *Service {
	if limit > 0 && limit <= MaxCodeBytes {
		s.maxCodeBytes = limit
	}
	return s
}

// Execute runs a JavaScript program. The outer call is synchronous:
// it returns only after the worker returns a result or an error.
func (s *Service) Execute(
	ctx context.Context,
	userID, assistantID uuid.UUID,
	code, description string,
	timeout time.Duration,
) (Result, error) {
	return s.execute(ctx, userID, assistantID, code, description, timeout, nil)
}

func (s *Service) ExecuteProgram(ctx context.Context, userID, assistantID uuid.UUID, code, description string, timeout time.Duration, program Program) (Result, error) {
	return s.execute(ctx, userID, assistantID, code, description, timeout, &program)
}

func (s *Service) execute(ctx context.Context, userID, assistantID uuid.UUID, code, description string, timeout time.Duration, program *Program) (Result, error) {
	if strings.TrimSpace(code) == "" {
		return Result{}, domain.ValidationError("code is required")
	}
	if len(code) > s.maxCodeBytes {
		return Result{}, domain.ValidationError("code exceeds %d bytes", s.maxCodeBytes)
	}
	if timeout <= 0 {
		timeout = s.defaultTimeout
	}
	if timeout > MaxTimeout {
		return Result{}, domain.ValidationError("timeout exceeds %s", MaxTimeout)
	}
	if s.executor == nil {
		return Result{}, domain.ValidationError("JavaScript worker is not configured")
	}

	requestID := id.New().String()
	started := s.now().UTC()
	in := Request{
		RequestID:   requestID,
		UserID:      userID.String(),
		AssistantID: assistantID.String(),
		Description: description,
		Code:        code,
		Timeout:     timeout,
	}
	var out Result
	var err error
	if program == nil {
		out, err = s.executor.Execute(ctx, in)
	} else if executor, ok := s.executor.(ProgramExecutor); ok {
		out, err = executor.ExecuteProgram(ctx, in, *program)
	} else {
		err = domain.ValidationError("JavaScript worker does not support programmatic tools")
	}
	finished := s.now().UTC()
	if err != nil {
		s.recordAudit(ctx, userID, assistantID, requestID, code, description, started, finished, out, err)
		return Result{}, err
	}
	s.recordAudit(ctx, userID, assistantID, requestID, code, description, started, finished, out, nil)
	return out, nil
}

func (s *Service) recordAudit(
	ctx context.Context,
	userID, assistantID uuid.UUID,
	requestID, code, description string,
	started, finished time.Time,
	out Result,
	execErr error,
) {
	if s.audit == nil {
		return
	}
	severity := audit.SeverityInfo
	outcome := audit.OutcomeSuccess
	if execErr != nil || !out.OK {
		severity = audit.SeverityWarn
		outcome = audit.OutcomeFailure
	}
	sum := sha256.Sum256([]byte(code))
	meta := map[string]any{
		"request_id":      requestID,
		"code_bytes":      len(code),
		"code_sha256":     hex.EncodeToString(sum[:]),
		"timed_out":       out.TimedOut,
		"memory_exceeded": out.MemoryExceeded,
		"duration_ms":     finished.Sub(started).Milliseconds(),
	}
	if description != "" {
		if len(description) > 512 {
			description = description[:512]
		}
		meta["description"] = description
	}
	if execErr != nil {
		meta["error"] = execErr.Error()
	}
	metaBytes, _ := json.Marshal(meta)
	_ = s.audit.RecordHighVolume(ctx, audit.Event{
		Category:     audit.CategoryCodeExec,
		Action:       "code.exec",
		Severity:     severity,
		Outcome:      outcome,
		ActorType:    audit.ActorAgent,
		ActorID:      assistantID.String(),
		TargetUserID: userID.String(),
		AssistantID:  assistantID.String(),
		ResourceType: "code_exec",
		ResourceID:   requestID,
		Metadata:     metaBytes,
		Timestamp:    finished,
	})
}
