package credit

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ParseUSDToMicros converts a decimal USD string (up to 6 decimal places, e.g. "10", "0.25", "-1.500001")
// into exact integer USD micros (1 USD = 1,000,000 micros) without floating-point rounding drift.
func ParseUSDToMicros(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("%w: empty USD amount", ErrInvalidDelta)
	}
	neg := false
	switch s[0] {
	case '-':
		neg = true
		s = s[1:]
	case '+':
		s = s[1:]
	}
	if s == "" {
		return 0, fmt.Errorf("%w: invalid USD amount %q", ErrInvalidDelta, raw)
	}

	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return 0, fmt.Errorf("%w: invalid USD amount %q", ErrInvalidDelta, raw)
	}
	wholeStr := parts[0]
	fracStr := ""
	if len(parts) == 2 {
		fracStr = parts[1]
	}
	if wholeStr == "" && fracStr == "" {
		return 0, fmt.Errorf("%w: invalid USD amount %q", ErrInvalidDelta, raw)
	}
	if wholeStr == "" {
		wholeStr = "0"
	}
	if len(fracStr) > 6 {
		return 0, fmt.Errorf("%w: USD amount %q supports at most 6 decimal places", ErrInvalidDelta, raw)
	}
	for _, r := range wholeStr {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%w: invalid USD amount %q", ErrInvalidDelta, raw)
		}
	}
	for _, r := range fracStr {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("%w: invalid USD amount %q", ErrInvalidDelta, raw)
		}
	}

	whole, err := strconv.ParseInt(wholeStr, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: USD amount %q out of range", ErrInvalidDelta, raw)
	}
	paddedFrac := fracStr + strings.Repeat("0", 6-len(fracStr))
	frac, err := strconv.ParseInt(paddedFrac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid USD fraction in %q", ErrInvalidDelta, raw)
	}
	if whole > (math.MaxInt64-frac)/USDMicrosPerDollar {
		return 0, fmt.Errorf("%w: USD amount %q overflows int64", ErrInvalidDelta, raw)
	}
	total := whole*USDMicrosPerDollar + frac
	if neg {
		total = -total
	}
	return total, nil
}
