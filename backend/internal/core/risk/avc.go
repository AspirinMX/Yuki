package risk

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
)

type compiledPattern struct {
	raw string
	re  *regexp.Regexp
}

// PolicyCache holds the active versioned risk policy in memory with pre-compiled regexes
// and guarantees monotonic version progression under concurrent Redis/HTTP updates.
type PolicyCache struct {
	mu       sync.RWMutex
	current  Policy
	patterns []compiledPattern
}

// NewPolicyCache creates a cache seeded with the default baseline policy at version 0.
func NewPolicyCache() *PolicyCache {
	return &PolicyCache{
		current: Policy{
			Version: 0,
			Active:  true,
			Spec:    DefaultPolicySpec(),
			Note:    "in-memory baseline before PostgreSQL sync",
		},
	}
}

// Apply atomically replaces the cached policy if and only if p.Version > current.Version
// (or both are version 0 during bootstrap) and the spec validates cleanly.
func (c *PolicyCache) Apply(p Policy) (bool, error) {
	if err := p.Spec.Validate(); err != nil {
		return false, err
	}
	compiled := make([]compiledPattern, 0, len(p.Spec.ToolAVC.BlockedArgPatterns))
	for _, pat := range p.Spec.ToolAVC.BlockedArgPatterns {
		re, err := regexp.Compile(pat)
		if err != nil {
			return false, err
		}
		compiled = append(compiled, compiledPattern{raw: pat, re: re})
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if p.Version <= c.current.Version && c.current.Version > 0 {
		return false, nil
	}
	c.current = p
	c.patterns = compiled
	return true, nil
}

// Current returns a snapshot of the active policy.
func (c *PolicyCache) Current() Policy {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.current
}

// EvaluateTool runs deterministic Access Vector Cache (AVC) evaluation on an outbound tool call
// before Review Agent evaluation and execution.
func (c *PolicyCache) EvaluateTool(userID, toolName, argsJSON string, callsInRun int) ToolAVCDecision {
	c.mu.RLock()
	p := c.current
	pats := c.patterns
	c.mu.RUnlock()

	tool := strings.TrimSpace(toolName)
	uid := strings.TrimSpace(userID)

	// 1. Per-user overrides (highest priority for rapid tenant containment).
	if ov, ok := p.Spec.UserOverrides[uid]; ok {
		if ov.DisableSandbox && strings.HasPrefix(tool, "sandbox_") {
			return ToolAVCDecision{
				Action:        ActionDeny,
				Rule:          "user_override.disable_sandbox",
				Reason:        fmt.Sprintf("sandbox tools are disabled for user %s by active risk policy v%d", uid, p.Version),
				PolicyVersion: p.Version,
			}
		}
		if matched, rule := matchToolList(tool, ov.DeniedTools); matched {
			return ToolAVCDecision{
				Action:        ActionDeny,
				Rule:          "user_override.denied_tools:" + rule,
				Reason:        fmt.Sprintf("tool %q is denied for user %s by risk policy v%d", tool, uid, p.Version),
				PolicyVersion: p.Version,
			}
		}
		if ov.MaxCallsPerRun != nil && *ov.MaxCallsPerRun > 0 && callsInRun >= *ov.MaxCallsPerRun {
			return ToolAVCDecision{
				Action:        ActionDeny,
				Rule:          "user_override.max_calls_per_run",
				Reason:        fmt.Sprintf("tool call budget exceeded (%d >= %d) for user %s under risk policy v%d", callsInRun, *ov.MaxCallsPerRun, uid, p.Version),
				PolicyVersion: p.Version,
			}
		}
	}

	// 2. Global denied tool patterns (exact or prefix wildcard like "sandbox_*").
	if matched, rule := matchToolList(tool, p.Spec.ToolAVC.DeniedTools); matched {
		return ToolAVCDecision{
			Action:        ActionDeny,
			Rule:          "tool_avc.denied_tools:" + rule,
			Reason:        fmt.Sprintf("tool %q is blocked by global risk policy v%d (rule %q)", tool, p.Version, rule),
			PolicyVersion: p.Version,
		}
	}

	// 3. Global per-run tool call cap.
	if maxCalls := p.Spec.ToolAVC.MaxCallsPerRun; maxCalls > 0 && callsInRun >= maxCalls {
		return ToolAVCDecision{
			Action:        ActionDeny,
			Rule:          "tool_avc.max_calls_per_run",
			Reason:        fmt.Sprintf("global per-run tool call cap reached (%d >= %d) under risk policy v%d", callsInRun, maxCalls, p.Version),
			PolicyVersion: p.Version,
		}
	}

	// 4. Global blocked argument regexes (e.g., destructive shell patterns or exfil URLs).
	if argsJSON != "" {
		for _, cp := range pats {
			if cp.re.MatchString(argsJSON) {
				return ToolAVCDecision{
					Action:        ActionDeny,
					Rule:          "tool_avc.blocked_arg_pattern:" + cp.raw,
					Reason:        fmt.Sprintf("tool %q arguments matched blocked risk pattern under policy v%d", tool, p.Version),
					PolicyVersion: p.Version,
				}
			}
		}
	}

	// 5. Dynamic escalation to Review Agent (user override or global).
	if ov, ok := p.Spec.UserOverrides[uid]; ok {
		if matched, rule := matchToolList(tool, ov.ReviewRequiredTools); matched {
			return ToolAVCDecision{
				Action:        ActionRequireReview,
				Rule:          "user_override.review_required:" + rule,
				Reason:        fmt.Sprintf("tool %q requires Review Agent approval for user %s under policy v%d", tool, uid, p.Version),
				PolicyVersion: p.Version,
			}
		}
	}
	if matched, rule := matchToolList(tool, p.Spec.ToolAVC.ReviewRequiredTools); matched {
		return ToolAVCDecision{
			Action:        ActionRequireReview,
			Rule:          "tool_avc.review_required:" + rule,
			Reason:        fmt.Sprintf("tool %q requires Review Agent approval under policy v%d", tool, p.Version),
			PolicyVersion: p.Version,
		}
	}

	return ToolAVCDecision{
		Action:        ActionAllow,
		Rule:          "default_allow",
		PolicyVersion: p.Version,
	}
}

func matchToolList(tool string, patterns []string) (bool, string) {
	for _, raw := range patterns {
		pat := strings.TrimSpace(raw)
		if pat == "" {
			continue
		}
		if pat == "*" || pat == tool {
			return true, pat
		}
		if strings.HasSuffix(pat, "*") {
			prefix := strings.TrimSuffix(pat, "*")
			if strings.HasPrefix(tool, prefix) {
				return true, pat
			}
		}
	}
	return false, ""
}
