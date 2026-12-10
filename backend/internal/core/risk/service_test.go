package risk_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/risk"
)

type fakeRiskRepo struct {
	policies    []risk.Policy
	auditEvents []audit.Event
}

type fakeBroadcaster struct {
	versions []int64
}

func (b *fakeBroadcaster) PublishRiskPolicyVersion(_ context.Context, version int64) error {
	b.versions = append(b.versions, version)
	return nil
}

func (f *fakeRiskRepo) GetActivePolicy(_ context.Context) (risk.Policy, error) {
	return f.policies[len(f.policies)-1], nil
}

func (f *fakeRiskRepo) ListPolicies(_ context.Context, limit int) ([]risk.Policy, error) {
	if limit > len(f.policies) {
		limit = len(f.policies)
	}
	return f.policies[:limit], nil
}

func (f *fakeRiskRepo) DispatchPolicy(
	_ context.Context,
	spec risk.PolicySpec,
	note string,
	actorID uuid.UUID,
	auditEvent audit.Event,
) (risk.Policy, audit.Event, error) {
	nextVer := int64(len(f.policies) + 1)
	p := risk.Policy{
		Version:   nextVer,
		Active:    true,
		Spec:      spec,
		Note:      note,
		CreatedBy: &actorID,
		CreatedAt: time.Now().UTC(),
	}
	f.policies = append(f.policies, p)
	auditEvent.ResourceID = "v" + string(rune('0'+nextVer))
	f.auditEvents = append(f.auditEvents, auditEvent)
	return p, auditEvent, nil
}

func TestPolicyCacheMonotonicAndToolAVC(t *testing.T) {
	cache := risk.NewPolicyCache()

	specV2 := risk.DefaultPolicySpec()
	specV2.ToolAVC.DeniedTools = []string{"sandbox_file_*", "tavily_search"}
	specV2.ToolAVC.ReviewRequiredTools = []string{"sandbox_shell_exec"}
	specV2.ToolAVC.BlockedArgPatterns = []string{`rm\s+-rf\s+/`, `curl\s+.*\|\s*sh`}
	specV2.ToolAVC.MaxCallsPerRun = 10
	capTwo := 2
	specV2.UserOverrides = map[string]risk.UserOverride{
		"user-blocked": {DisableSandbox: true},
		"user-tight":   {MaxCallsPerRun: &capTwo},
	}

	applied, err := cache.Apply(risk.Policy{Version: 2, Active: true, Spec: specV2})
	if err != nil || !applied {
		t.Fatalf("expected v2 apply to succeed, applied=%v err=%v", applied, err)
	}

	// Stale v1 must be ignored monotonically.
	appliedOld, err := cache.Apply(risk.Policy{Version: 1, Active: true, Spec: risk.DefaultPolicySpec()})
	if err != nil || appliedOld {
		t.Fatalf("expected stale v1 to be ignored, applied=%v err=%v", appliedOld, err)
	}

	// Prefix wildcard deny.
	if d := cache.EvaluateTool("u1", "sandbox_file_write", `{"path":"a"}`, 0); d.Action != risk.ActionDeny {
		t.Fatalf("expected wildcard deny, got %+v", d)
	}
	// Exact deny.
	if d := cache.EvaluateTool("u1", "tavily_search", `{}`, 0); d.Action != risk.ActionDeny {
		t.Fatalf("expected exact deny, got %+v", d)
	}
	// Regex blocked arg pattern.
	if d := cache.EvaluateTool("u1", "sandbox_shell_exec", `{"command":"rm -rf /etc"}`, 0); d.Action != risk.ActionDeny {
		t.Fatalf("expected regex deny, got %+v", d)
	}
	// Review escalation when args are clean.
	if d := cache.EvaluateTool("u1", "sandbox_shell_exec", `{"command":"ls -la"}`, 0); d.Action != risk.ActionRequireReview {
		t.Fatalf("expected require_review, got %+v", d)
	}
	// Per-user sandbox kill switch.
	if d := cache.EvaluateTool("user-blocked", "sandbox_shell_exec", `{"command":"echo hi"}`, 0); d.Action != risk.ActionDeny {
		t.Fatalf("expected user disable_sandbox deny, got %+v", d)
	}
	// Per-user max calls cap.
	if d := cache.EvaluateTool("user-tight", "send_message", `{"text":"hi"}`, 2); d.Action != risk.ActionDeny {
		t.Fatalf("expected user cap deny, got %+v", d)
	}
	// Clean allowed tool.
	if d := cache.EvaluateTool("u1", "send_message", `{"text":"hello"}`, 1); d.Action != risk.ActionAllow {
		t.Fatalf("expected allow, got %+v", d)
	}
}

func TestDispatchPolicyValidatesAndBroadcastsVersion(t *testing.T) {
	repo := &fakeRiskRepo{
		policies: []risk.Policy{{Version: 1, Active: true, Spec: risk.DefaultPolicySpec()}},
	}
	broadcaster := &fakeBroadcaster{}
	svc := risk.NewService(repo, broadcaster)

	bad := risk.DefaultPolicySpec()
	bad.ToolAVC.BlockedArgPatterns = []string{"[unclosed"}
	if _, err := svc.DispatchPolicy(context.Background(), risk.DispatchRequest{
		ActorID: uuid.New(),
		Spec:    bad,
	}); err == nil {
		t.Fatalf("expected invalid regex to be rejected")
	}

	good := risk.DefaultPolicySpec()
	good.SandboxEgress.BlockedDomains = []string{"domain:evil.example"}
	good.ToolAVC.DeniedTools = []string{"dangerous_tool"}
	pol, err := svc.DispatchPolicy(context.Background(), risk.DispatchRequest{
		ActorID:   uuid.New(),
		RequestID: "req-1",
		IP:        "10.0.0.1",
		Note:      "Emergency containment",
		Spec:      good,
	})
	if err != nil {
		t.Fatalf("DispatchPolicy failed: %v", err)
	}
	if pol.Version != 2 {
		t.Fatalf("expected version 2, got %d", pol.Version)
	}
	if svc.CurrentPolicy().Version != 2 {
		t.Fatalf("expected local cache hot-updated to v2")
	}
	if len(broadcaster.versions) != 1 || broadcaster.versions[0] != 2 {
		t.Fatalf("expected broadcasted version [2], got %+v", broadcaster.versions)
	}
	if len(repo.auditEvents) != 1 || repo.auditEvents[0].Action != "admin.risk_policy.dispatched" {
		t.Fatalf("expected control-plane audit event, got %+v", repo.auditEvents)
	}
}
