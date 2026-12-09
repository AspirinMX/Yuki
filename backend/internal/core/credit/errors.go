package credit

import "errors"

var (
	ErrPriceMissing = errors.New("credit price is not configured")
	ErrInsufficient = errors.New("insufficient credits")
	ErrFrozen       = errors.New("credit account is frozen")
	ErrInvalidDelta = errors.New("invalid credit delta")
)
