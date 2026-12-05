package risk

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	ActionAllow         = "allow"
	ActionDeny          = "deny"
	ActionRequireReview = "require_review"
)

// Policy represents one immutable versioned snapshot of the platform risk control policy.
type Policy struct {
	Version   int64      `json:"version"`
	Active    bool       `json:"active"`
	Spec      PolicySpec `json:"spec"`
	Note      string     `json:"note"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// PolicySpec defines all centrally-dispatched runtime risk policies distributed over Kafka (yuki.risk.policy.v1).
type PolicySpec struct {
	ToolAVC       ToolAVCConfig           `json:"tool_avc"`
	SandboxEgress SandboxEgressConfig     `json:"sandbox_egress"`
	SELinuxAVC    SELinuxAVCConfig        `json:"selinux_avc"`
	LLMAudit      LLMAuditConfig          `json:"llm_audit"`
	UserOverrides map[string]UserOverride `json:"user_overrides,omitempty"`
}

// ToolAVCConfig controls static pre-execution Access Vector Cache checks before the Review Agent runs.
type ToolAVCConfig struct {
	DeniedTools         []string `json:"denied_tools"`
	ReviewRequiredTools []string `json:"review_required_tools"`
	MaxCallsPerRun      int      `json:"max_calls_per_run"`
	BlockedArgPatterns  []string `json:"blocked_arg_patterns"`
}

// SandboxEgressConfig defines dynamic egress blacklist rules synced to the external Xray RoutingService gRPC API.
type SandboxEgressConfig struct {
	BlockedDomains     []string `json:"blocked_domains"`
	BlockedIPs         []string `json:"blocked_ips"`
	BlockedPorts       []string `json:"blocked_ports"`
	BlockBitTorrent    bool     `json:"block_bittorrent"`
	AllowedRustFSHosts []string `json:"allowed_rustfs_hosts"`
}

// SELinuxAVCConfig defines automated response to Linux SELinux AVC denials emitted by sandboxes.
type SELinuxAVCConfig struct {
	AutoKillOnAVC  bool `json:"auto_kill_on_avc"`
	AlertThreshold int  `json:"alert_threshold"`
}

// LLMAuditConfig toggles raw OpenAI Responses API JSON archiving (always stripping Base64 payloads).
type LLMAuditConfig struct {
	CaptureRawRequest bool `json:"capture_raw_request"`
	StripBase64       bool `json:"strip_base64"`
}

// UserOverride applies per-user risk tightening without impacting other tenants.
type UserOverride struct {
	DisableSandbox      bool     `json:"disable_sandbox,omitempty"`
	DeniedTools         []string `json:"denied_tools,omitempty"`
	ReviewRequiredTools []string `json:"review_required_tools,omitempty"`
	MaxCallsPerRun      *int     `json:"max_calls_per_run,omitempty"`
}

// ToolAVCDecision is the deterministic output of evaluating a tool call against the active Policy.
type ToolAVCDecision struct {
	Action        string `json:"action"`
	Rule          string `json:"rule"`
	Reason        string `json:"reason"`
	PolicyVersion int64  `json:"policy_version"`
}

// DispatchRequest holds Admin Console input and HTTP request context for dispatching a new policy version.
type DispatchRequest struct {
	ActorID   uuid.UUID
	RequestID string
	TraceID   string
	IP        string
	UserAgent string
	Note      string
	Spec      PolicySpec
}

// DefaultPolicySpec returns the Phase 2 baseline risk control policy matching migration 00003.
func DefaultPolicySpec() PolicySpec {
	return PolicySpec{
		ToolAVC: ToolAVCConfig{
			DeniedTools:         []string{},
			ReviewRequiredTools: []string{},
			MaxCallsPerRun:      0,
			BlockedArgPatterns:  []string{},
		},
		SandboxEgress: SandboxEgressConfig{
			BlockedDomains:     []string{},
			BlockedIPs:         []string{},
			BlockedPorts:       []string{"25", "465", "587", "6881-6889", "6969"},
			BlockBitTorrent:    true,
			AllowedRustFSHosts: []string{"yuki-rustfs:9000", "rustfs.internal:9000"},
		},
		SELinuxAVC: SELinuxAVCConfig{
			AutoKillOnAVC:  true,
			AlertThreshold: 1,
		},
		LLMAudit: LLMAuditConfig{
			CaptureRawRequest: true,
			StripBase64:       true,
		},
		UserOverrides: map[string]UserOverride{},
	}
}

// Validate checks syntactic and semantic invariants on a PolicySpec before persistence or dispatch.
func (s PolicySpec) Validate() error {
	if s.ToolAVC.MaxCallsPerRun < 0 {
		return fmt.Errorf("tool_avc.max_calls_per_run must be >= 0")
	}
	for i, pat := range s.ToolAVC.BlockedArgPatterns {
		if strings.TrimSpace(pat) == "" {
			return fmt.Errorf("tool_avc.blocked_arg_patterns[%d] cannot be empty", i)
		}
		if _, err := regexp.Compile(pat); err != nil {
			return fmt.Errorf("tool_avc.blocked_arg_patterns[%d] invalid regex %q: %w", i, pat, err)
		}
	}
	if s.SELinuxAVC.AlertThreshold < 0 {
		return fmt.Errorf("selinux_avc.alert_threshold must be >= 0")
	}
	for uid, ov := range s.UserOverrides {
		if strings.TrimSpace(uid) == "" {
			return fmt.Errorf("user_overrides cannot contain empty user key")
		}
		if ov.MaxCallsPerRun != nil && *ov.MaxCallsPerRun < 0 {
			return fmt.Errorf("user_overrides[%s].max_calls_per_run must be >= 0", uid)
		}
	}
	return nil
}
