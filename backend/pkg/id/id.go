package id

import (
	"fmt"

	"github.com/google/uuid"
)

// New generates a time-ordered UUIDv7 identifier.
func New() uuid.UUID {
	u, err := uuid.NewV7()
	if err != nil {
		return uuid.New()
	}
	return u
}

// Parse parses a canonical UUID string.
func Parse(raw string) (uuid.UUID, error) {
	u, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, fmt.Errorf("invalid uuid %q: %w", raw, err)
	}
	return u, nil
}
