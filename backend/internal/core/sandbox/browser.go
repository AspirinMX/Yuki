package sandbox

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
)

const (
	// MaxBrowserActions bounds one browser tool call.
	MaxBrowserActions = 32
	// MaxBrowserTextBytes bounds type/evaluate payloads.
	MaxBrowserTextBytes = 16 * 1024
	// MaxBrowserSelectorBytes bounds CSS selectors.
	MaxBrowserSelectorBytes = 1024
	// MaxBrowserScreenshots bounds exported screenshots per call.
	MaxBrowserScreenshots = 3
	// MaxBrowserActionTimeoutMS bounds a single action.
	MaxBrowserActionTimeoutMS = 15_000

	maxBrowserScreenshotBytes = 8 * 1024 * 1024
)

var browserScreenshotPath = regexp.MustCompile(`^browser-[0-9a-f]{32}-[1-3]\.png$`)

// BrowserAction is one CDP-backed browser step executed inside the sandbox.
type BrowserAction struct {
	Type       string `json:"type"`
	URL        string `json:"url,omitempty"`
	Selector   string `json:"selector,omitempty"`
	Text       string `json:"text,omitempty"`
	Expression string `json:"expression,omitempty"`
	Format     string `json:"format,omitempty"`
	FullPage   bool   `json:"full_page,omitempty"`
	Submit     bool   `json:"submit,omitempty"`
	TimeoutMS  int    `json:"timeout_ms,omitempty"`
}

// BrowserRequest is the payload accepted by the sandbox browser tool.
type BrowserRequest struct {
	Actions []BrowserAction `json:"actions"`
}

// BrowserActionResult reports the outcome of one action.
type BrowserActionResult struct {
	Type      string `json:"type"`
	OK        bool   `json:"ok"`
	Output    string `json:"output,omitempty"`
	Error     string `json:"error,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// BrowserResult is the outcome of one browser tool call.
type BrowserResult struct {
	Results         []BrowserActionResult `json:"results"`
	ScreenshotPaths []string              `json:"screenshot_paths,omitempty"`
	Screenshots     []FileExportResult    `json:"screenshots,omitempty"`
}

// HasFailure reports whether any action failed.
func (r BrowserResult) HasFailure() bool {
	for _, result := range r.Results {
		if !result.OK {
			return true
		}
	}
	return false
}

// BrowserGuest executes browser actions through the authenticated sandboxd endpoint.
type BrowserGuest interface {
	RunBrowser(context.Context, GuestTarget, BrowserRequest) (BrowserResult, error)
}

// Validate checks the action list before it reaches the guest.
func (r *BrowserRequest) Validate() error {
	if len(r.Actions) == 0 {
		return fmt.Errorf("at least one browser action is required")
	}
	if len(r.Actions) > MaxBrowserActions {
		return fmt.Errorf("browser action count %d exceeds limit %d", len(r.Actions), MaxBrowserActions)
	}
	screenshots := 0
	for i := range r.Actions {
		action := &r.Actions[i]
		action.Type = strings.ToLower(strings.TrimSpace(action.Type))
		action.URL = strings.TrimSpace(action.URL)
		action.Selector = strings.TrimSpace(action.Selector)
		action.Format = strings.ToLower(strings.TrimSpace(action.Format))
		if action.TimeoutMS < 0 || action.TimeoutMS > MaxBrowserActionTimeoutMS {
			return fmt.Errorf("actions[%d].timeout_ms must be between 0 and %d", i, MaxBrowserActionTimeoutMS)
		}
		if len(action.Selector) > MaxBrowserSelectorBytes {
			return fmt.Errorf("actions[%d].selector exceeds %d bytes", i, MaxBrowserSelectorBytes)
		}
		switch action.Type {
		case "navigate":
			if err := validateBrowserURL(action.URL); err != nil {
				return fmt.Errorf("actions[%d]: %w", i, err)
			}
		case "wait", "click":
			if action.Selector == "" {
				return fmt.Errorf("actions[%d].selector is required for %s", i, action.Type)
			}
		case "type":
			if action.Selector == "" {
				return fmt.Errorf("actions[%d].selector is required for type", i)
			}
			if len(action.Text) > MaxBrowserTextBytes {
				return fmt.Errorf("actions[%d].text exceeds %d bytes", i, MaxBrowserTextBytes)
			}
		case "extract":
			switch action.Format {
			case "", "text", "html", "markdown":
			default:
				return fmt.Errorf("actions[%d].format must be text, html, or markdown", i)
			}
		case "evaluate":
			if strings.TrimSpace(action.Expression) == "" {
				return fmt.Errorf("actions[%d].expression is required for evaluate", i)
			}
			if len(action.Expression) > MaxBrowserTextBytes {
				return fmt.Errorf("actions[%d].expression exceeds %d bytes", i, MaxBrowserTextBytes)
			}
		case "screenshot":
			screenshots++
			if screenshots > MaxBrowserScreenshots {
				return fmt.Errorf("browser action count exceeds %d screenshots", MaxBrowserScreenshots)
			}
		case "reload", "back", "forward":
		default:
			return fmt.Errorf("actions[%d].type %q is not supported", i, action.Type)
		}
	}
	return nil
}

func validateBrowserURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid browser URL %q", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("browser URL scheme must be http or https")
	}
	if u.User != nil {
		return fmt.Errorf("browser URL must not contain credentials")
	}
	return nil
}

// RunBrowser executes a bounded browser action list inside the assistant sandbox.
func (s *Service) RunBrowser(ctx context.Context, userID, assistantID uuid.UUID, in BrowserRequest) (BrowserResult, error) {
	if err := in.Validate(); err != nil {
		return BrowserResult{}, domain.ValidationError("%s", err.Error())
	}
	guest, ok := s.guest.(BrowserGuest)
	if !ok {
		return BrowserResult{}, domain.ValidationError("sandbox browser is not configured")
	}
	inst, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return BrowserResult{}, err
	}
	defer release()

	out, err := guest.RunBrowser(ctx, target, in)
	auditErr := err
	if err == nil && out.HasFailure() {
		auditErr = fmt.Errorf("one or more browser actions failed")
	}
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.browser", auditErr, map[string]any{
		"action_count": len(in.Actions),
	})
	if err != nil {
		return BrowserResult{}, err
	}

	paths := out.ScreenshotPaths
	out.ScreenshotPaths = nil
	out.Screenshots = nil
	if len(paths) == 0 {
		return out, nil
	}
	if s.media == nil {
		return BrowserResult{}, domain.ValidationError("media service is not configured")
	}
	if len(paths) > MaxBrowserScreenshots {
		return BrowserResult{}, domain.ValidationError("too many browser screenshots")
	}
	for _, path := range paths {
		if !browserScreenshotPath.MatchString(path) {
			return BrowserResult{}, domain.ValidationError("invalid browser screenshot path")
		}
	}
	for _, path := range paths {
		file, err := s.exportFile(ctx, userID, assistantID, inst, target, path, path, maxBrowserScreenshotBytes)
		if err != nil {
			return BrowserResult{}, err
		}
		out.Screenshots = append(out.Screenshots, file)
	}
	return out, nil
}
