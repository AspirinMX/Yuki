package sandbox_test

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/risk"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
	"github.com/AspirinMX/yuki/pkg/id"
)

type avcGuest struct {
	fakeGuest
	denials []string
	target  sandbox.GuestTarget
}

func (g *avcGuest) ListAVCDenials(_ context.Context, target sandbox.GuestTarget) ([]string, error) {
	g.target = target
	return g.denials, nil
}

type spySandboxAudit struct {
	mu     sync.Mutex
	events []audit.Event
}

func (s *spySandboxAudit) RecordHighVolume(_ context.Context, ev audit.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, ev)
	return nil
}

func (s *spySandboxAudit) RecordSELinuxAVC(ctx context.Context, userID, assistantID, sandboxID, rawLine string) (audit.SELinuxAVC, bool, error) {
	parsed, ok := audit.ParseSELinuxAVC(rawLine)
	if !ok {
		return audit.SELinuxAVC{}, false, nil
	}
	_ = s.RecordHighVolume(ctx, audit.Event{
		Category:     audit.CategorySELinuxAVC,
		Action:       "sandbox.selinux.avc_denied",
		Severity:     audit.SeverityCritical,
		Outcome:      audit.OutcomeDenied,
		ActorType:    audit.ActorSandbox,
		ActorID:      userID,
		TargetUserID: userID,
		AssistantID:  assistantID,
		SandboxID:    sandboxID,
	})
	return parsed, true, nil
}

func TestSandboxAuditAndSELinuxAVCAutoKill(t *testing.T) {
	repo := newMemSandboxRepo()
	prov := &fakeProvider{}
	guest := &fakeGuest{}
	auditSpy := &spySandboxAudit{}
	riskSvc := risk.NewService(nil, "", "") // default baseline has auto_kill_on_avc = true

	svc := sandbox.NewService(repo, prov, guest, nil, sandbox.Config{
		TemplateID:     "yuki-sandbox-base-v1",
		IdleTimeoutSec: 900,
	}).WithAuditAndRisk(auditSpy, riskSvc)

	uid := id.New()
	aid := id.New()

	_, err := svc.OpenShell(context.Background(), uid, aid, "/workspace", nil)
	require.NoError(t, err)
	st, err := svc.GetStatus(context.Background(), uid, aid)
	require.NoError(t, err)
	require.Equal(t, sandbox.StatusRunning, st.Status)

	// Simulate an SELinux AVC escape attempt from inside the microVM.
	const avcLine = `type=AVC msg=audit(1733100001.222:99): avc:  denied  { read } for  pid=4102 comm="python3" path="/etc/shadow" scontext=system_u:system_r:yuki_sandbox_t:s0 tcontext=system_u:object_r:shadow_t:s0 tclass=file permissive=0`
	parsed, matched, err := svc.HandleSELinuxAVC(context.Background(), uid, aid, st.ExternalSandboxID, avcLine)
	require.NoError(t, err)
	require.True(t, matched)
	require.Equal(t, "python3", parsed.Comm)
	require.Equal(t, "/etc/shadow", parsed.Path)

	// Active risk policy has auto_kill_on_avc=true -> provider DeleteSandbox called & status reset to cold!
	require.Equal(t, 1, prov.deleted)
	after, err := svc.GetStatus(context.Background(), uid, aid)
	require.NoError(t, err)
	require.Equal(t, sandbox.StatusCold, after.Status)

	// Verify sandbox_call (shell.open), selinux_avc, and sandbox_call (lifecycle.reset) events were all emitted.
	cats := map[string]int{}
	for _, ev := range auditSpy.events {
		cats[ev.Category]++
	}
	require.Equal(t, 2, cats[audit.CategorySandboxCall])
	require.Equal(t, 1, cats[audit.CategorySELinuxAVC])
}

func TestCollectAVCDenialsHonorsEnforcementAndInstanceIdentity(t *testing.T) {
	ctx := t.Context()
	repo, provider := newMemSandboxRepo(), &fakeProvider{}
	guest, auditSpy := &avcGuest{}, &spySandboxAudit{}
	riskSvc := risk.NewService(nil, "", "")
	svc := sandbox.NewService(repo, provider, guest, nil, sandbox.Config{}).WithAuditAndRisk(auditSpy, riskSvc)
	uid, aid := id.New(), id.New()
	inst, target, err := svc.EnsureRunning(ctx, uid, aid)
	require.NoError(t, err)

	const avc = `type=AVC msg=audit(1733100001.222:99): avc: denied { read } scontext=system_u:system_r:yuki_workspace_t:s0 tclass=file permissive=`
	guest.denials = []string{avc + "1"}
	require.NoError(t, svc.CollectAVCDenials(ctx, 25))
	require.Equal(t, target, guest.target)
	require.Zero(t, provider.deleted)
	require.Len(t, auditSpy.events, 1)

	guest.denials = []string{avc + "0"}
	require.NoError(t, svc.CollectAVCDenials(ctx, 25))
	require.Equal(t, 1, provider.deleted)
	replacement, _, err := svc.EnsureRunning(ctx, uid, aid)
	require.NoError(t, err)
	require.NotEqual(t, inst.ExternalSandboxID, replacement.ExternalSandboxID)

	_, matched, err := svc.HandleSELinuxAVC(ctx, uid, aid, inst.ExternalSandboxID, avc+"0")
	require.NoError(t, err)
	require.True(t, matched)
	require.Equal(t, 1, provider.deleted)
}
