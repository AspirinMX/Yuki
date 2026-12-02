package risk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
	"github.com/AspirinMX/yuki/pkg/pagination"
)

// Service manages risk policy lifecycle, Admin dispatch (via PG + Outbox -> Kafka compacted topic),
// Kafka hot-reload cache synchronization, and runtime Tool AVC / SELinux / LLM audit checks.
type Service struct {
	repo       Repository
	cache      *PolicyCache
	auditTopic string
	riskTopic  string
	nowFunc    func() time.Time
}

// NewService constructs a risk control Service backed by an in-memory PolicyCache.
func NewService(repo Repository, auditTopic, riskTopic string) *Service {
	if strings.TrimSpace(auditTopic) == "" {
		auditTopic = audit.DefaultAuditTopic
	}
	if strings.TrimSpace(riskTopic) == "" {
		riskTopic = audit.DefaultRiskPolicyTopic
	}
	return &Service{
		repo:       repo,
		cache:      NewPolicyCache(),
		auditTopic: auditTopic,
		riskTopic:  riskTopic,
		nowFunc:    time.Now,
	}
}

// LoadInitial loads the active policy snapshot from PostgreSQL at service startup.
func (s *Service) LoadInitial(ctx context.Context) (Policy, error) {
	if s.repo == nil {
		return s.cache.Current(), nil
	}
	p, err := s.repo.GetActivePolicy(ctx)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return s.cache.Current(), nil
		}
		return Policy{}, err
	}
	if _, err := s.cache.Apply(p); err != nil {
		return Policy{}, fmt.Errorf("apply active risk policy v%d: %w", p.Version, err)
	}
	return s.cache.Current(), nil
}

// ApplyStreamedPolicy applies a policy pushed from Kafka (yuki.risk.policy.v1) if its version is newer.
func (s *Service) ApplyStreamedPolicy(p Policy) (bool, error) {
	return s.cache.Apply(p)
}

// CurrentPolicy returns the active in-memory risk policy snapshot.
func (s *Service) CurrentPolicy() Policy {
	return s.cache.Current()
}

// EvaluateTool runs pre-execution Tool AVC evaluation against the cached active policy.
func (s *Service) EvaluateTool(userID, toolName, argsJSON string, callsInRun int) ToolAVCDecision {
	return s.cache.EvaluateTool(userID, toolName, argsJSON, callsInRun)
}

// ShouldCaptureLLMRaw reports whether raw OpenAI Responses API JSON auditing is active.
func (s *Service) ShouldCaptureLLMRaw() bool {
	return s.cache.Current().Spec.LLMAudit.CaptureRawRequest
}

// ShouldAutoKillOnSELinuxAVC reports whether a sandbox SELinux AVC denial triggers automatic kill/reset.
func (s *Service) ShouldAutoKillOnSELinuxAVC() bool {
	return s.cache.Current().Spec.SELinuxAVC.AutoKillOnAVC
}

// ListPolicies returns recent risk policy versions for Admin Console inspection.
func (s *Service) ListPolicies(ctx context.Context, limit int) ([]Policy, error) {
	limit = pagination.ClampLimit(limit, 20, 100)
	if s.repo == nil {
		return []Policy{s.cache.Current()}, nil
	}
	return s.repo.ListPolicies(ctx, limit)
}

// DispatchPolicy validates and persists a new monotonic risk policy version in PostgreSQL,
// records a hash-chained control-plane audit event, emits BOTH Kafka outbox events
// (yuki.risk.policy.v1 for real-time cluster sync and yuki.audit.events.v1 for ClickHouse/RustFS),
// and immediately updates this node's local cache.
func (s *Service) DispatchPolicy(ctx context.Context, req DispatchRequest) (Policy, error) {
	if err := req.Spec.Validate(); err != nil {
		return Policy{}, fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}
	if s.repo == nil {
		return Policy{}, fmt.Errorf("risk repository not configured")
	}

	now := s.nowFunc().UTC()
	metaBytes, _ := json.Marshal(map[string]any{
		"note":                 req.Note,
		"denied_tools_count":   len(req.Spec.ToolAVC.DeniedTools),
		"blocked_domains_cnt":  len(req.Spec.SandboxEgress.BlockedDomains),
		"blocked_ips_cnt":      len(req.Spec.SandboxEgress.BlockedIPs),
		"auto_kill_on_avc":     req.Spec.SELinuxAVC.AutoKillOnAVC,
		"capture_raw_request":  req.Spec.LLMAudit.CaptureRawRequest,
		"user_overrides_count": len(req.Spec.UserOverrides),
	})

	auditEv := audit.Event{
		ID:           id.New(),
		Timestamp:    now,
		Category:     audit.CategoryControlPlane,
		Action:       "admin.risk_policy.dispatched",
		Severity:     audit.SeverityHigh,
		Outcome:      audit.OutcomeSuccess,
		ActorType:    audit.ActorAdmin,
		ActorID:      req.ActorID.String(),
		ResourceType: "risk_policy",
		RequestID:    req.RequestID,
		TraceID:      req.TraceID,
		IP:           req.IP,
		UserAgent:    req.UserAgent,
		Metadata:     metaBytes,
	}

	pol, _, err := s.repo.DispatchPolicy(ctx, req.Spec, req.Note, req.ActorID, auditEv, s.auditTopic, s.riskTopic)
	if err != nil {
		return Policy{}, err
	}
	_, _ = s.cache.Apply(pol)
	return pol, nil
}
