package pagination

const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// ClampLimit normalizes a page size into [1, MaxLimit].
func ClampLimit(limit, defaultLimit, maxLimit int) int {
	if defaultLimit <= 0 {
		defaultLimit = DefaultLimit
	}
	if maxLimit <= 0 {
		maxLimit = MaxLimit
	}
	if limit <= 0 {
		return defaultLimit
	}
	if limit > maxLimit {
		return maxLimit
	}
	return limit
}
