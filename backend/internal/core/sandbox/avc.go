package sandbox

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// CollectAVCDenials reads a rotating batch of authenticated guest audit logs.
func (s *Service) CollectAVCDenials(ctx context.Context, limit int) error {
	reader, ok := s.guest.(GuestAVCReader)
	if !ok || s.auditSink == nil {
		return nil
	}
	if limit <= 0 {
		limit = 25
	}
	instances, err := s.repo.ListRunningForAVC(ctx, limit)
	if err != nil {
		return err
	}
	var failures []error
	for _, inst := range instances {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		token, err := s.decryptToken(inst.AuthTokenEnc)
		if err == nil {
			err = s.collectGuestAVC(ctx, reader, inst, token)
		}
		if markErr := s.repo.MarkAVCChecked(ctx, inst.ID, inst.ExternalSandboxID, s.nowFunc().UTC()); markErr != nil {
			err = errors.Join(err, markErr)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("collect sandbox AVC %s: %w", inst.ID, err))
		}
	}
	return errors.Join(failures...)
}

func (s *Service) collectGuestAVC(ctx context.Context, reader GuestAVCReader, inst Instance, token string) error {
	pollCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	lines, err := reader.ListAVCDenials(pollCtx, GuestTarget{ExternalSandboxID: inst.ExternalSandboxID, AuthToken: token})
	cancel()
	if err != nil {
		return err
	}
	var failures []error
	shouldReset := false
	for _, line := range lines {
		avc, parsed, err := s.auditSink.RecordSELinuxAVC(ctx, inst.UserID.String(), inst.AssistantID.String(), inst.ExternalSandboxID, line)
		shouldReset = shouldReset || (parsed && !avc.Permissive)
		if err != nil {
			failures = append(failures, err)
		}
	}
	if shouldReset && s.avcPolicy != nil && s.avcPolicy.ShouldAutoKillOnSELinuxAVC() {
		if _, err := s.reset(ctx, inst.UserID, inst.AssistantID, inst.ExternalSandboxID); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
