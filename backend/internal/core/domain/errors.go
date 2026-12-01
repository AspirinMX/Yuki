package domain

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound      = errors.New("resource not found")
	ErrUnauthorized  = errors.New("unauthorized")
	ErrForbidden     = errors.New("forbidden")
	ErrConflict      = errors.New("resource conflict")
	ErrInvalidInput  = errors.New("invalid input")
	ErrInviteInvalid = errors.New("invite code is invalid, expired, disabled, or exhausted")
	ErrUserSuspended = errors.New("user account is suspended")
)

// ValidationError wraps ErrInvalidInput with a descriptive message.
func ValidationError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, args...))
}
