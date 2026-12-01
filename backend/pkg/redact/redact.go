package redact

import "strings"

// Secret masks a credential leaving only a short prefix/suffix hint for logs.
func Secret(value string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return ""
	}
	if len(v) <= 8 {
		return "****"
	}
	return v[:4] + "****" + v[len(v)-2:]
}
