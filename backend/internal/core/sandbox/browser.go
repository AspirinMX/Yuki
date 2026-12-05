package sandbox

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
)

const MaxPlaywrightScriptBytes = 32 * 1024
const MaxPlaywrightScreenshots = 3
const maxPlaywrightScreenshotBytes = 8 * 1024 * 1024

var playwrightScreenshotPath = regexp.MustCompile(`^browser-[0-9a-f]{32}-[1-3]\.png$`)

type PlaywrightRequest struct {
	Script string `json:"script"`
}

type PlaywrightResult struct {
	Output          string             `json:"output"`
	ExitCode        int                `json:"exit_code"`
	Truncated       bool               `json:"truncated,omitempty"`
	ScreenshotPaths []string           `json:"screenshot_paths,omitempty"`
	Screenshots     []FileExportResult `json:"screenshots,omitempty"`
}

// PlaywrightGuest executes scripts through the authenticated yuki-sandboxd endpoint.
type PlaywrightGuest interface {
	RunPlaywright(context.Context, GuestTarget, PlaywrightRequest) (PlaywrightResult, error)
}

func (s *Service) RunPlaywright(ctx context.Context, userID, assistantID uuid.UUID, in PlaywrightRequest) (PlaywrightResult, error) {
	if strings.TrimSpace(in.Script) == "" || len(in.Script) > MaxPlaywrightScriptBytes {
		return PlaywrightResult{}, domain.ValidationError("provide a Playwright script up to 32 KiB")
	}
	guest, ok := s.guest.(PlaywrightGuest)
	if !ok {
		return PlaywrightResult{}, domain.ValidationError("sandbox Playwright is not configured")
	}
	inst, target, release, err := s.beginGuestUse(ctx, userID, assistantID)
	if err != nil {
		return PlaywrightResult{}, err
	}
	defer release()

	out, err := guest.RunPlaywright(ctx, target, in)
	auditErr := err
	if err == nil && out.ExitCode != 0 {
		auditErr = fmt.Errorf("Playwright script exited with code %d", out.ExitCode)
	}
	s.recordSandboxAudit(ctx, userID, assistantID, inst.ExternalSandboxID, "sandbox.playwright", auditErr, map[string]any{"exit_code": out.ExitCode})
	if err != nil {
		return PlaywrightResult{}, err
	}
	paths := out.ScreenshotPaths
	out.ScreenshotPaths = nil
	out.Screenshots = nil
	if out.ExitCode != 0 || len(paths) == 0 {
		return out, nil
	}
	if s.media == nil {
		return PlaywrightResult{}, domain.ValidationError("media service is not configured")
	}
	if len(paths) > MaxPlaywrightScreenshots {
		return PlaywrightResult{}, domain.ValidationError("too many Playwright screenshots")
	}
	for _, path := range paths {
		if !playwrightScreenshotPath.MatchString(path) {
			return PlaywrightResult{}, domain.ValidationError("invalid Playwright screenshot path")
		}
	}
	for _, path := range paths {
		file, err := s.exportFile(ctx, userID, assistantID, inst, target, path, path, maxPlaywrightScreenshotBytes)
		if err != nil {
			return PlaywrightResult{}, err
		}
		out.Screenshots = append(out.Screenshots, file)
	}
	return out, nil
}
