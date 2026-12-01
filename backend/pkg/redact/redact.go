package redact

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

var sensitiveKeySubstrings = []string{
	"authorization",
	"api_key",
	"apikey",
	"password",
	"passwd",
	"secret",
	"refresh_token",
	"access_token",
	"auth_token",
	"cookie",
	"private_key",
}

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

// StripBase64DataURIs removes all inline `data:<mime>;base64,...` strings from a JSON payload
// (such as OpenAI Responses API input_image/input_file fields), replacing each with a compact
// deterministic digest marker so archived raw LLM requests stay tiny while remaining auditable.
func StripBase64DataURIs(rawJSON []byte) ([]byte, int) {
	return sanitizeJSON(rawJSON, false)
}

// SanitizeAuditJSON strips both inline Base64 data URIs and sensitive credential JSON fields.
func SanitizeAuditJSON(rawJSON []byte) ([]byte, int) {
	return sanitizeJSON(rawJSON, true)
}

func sanitizeJSON(rawJSON []byte, redactSecrets bool) ([]byte, int) {
	if len(rawJSON) == 0 {
		return rawJSON, 0
	}
	var parsed any
	if err := json.Unmarshal(rawJSON, &parsed); err != nil {
		// Fall back to string-level strip if non-JSON text was passed.
		if s, ok := stripBase64String(string(rawJSON)); ok {
			return []byte(s), 1
		}
		return rawJSON, 0
	}
	var stripped int
	cleaned := walkJSONValue(parsed, redactSecrets, &stripped)
	out, err := json.Marshal(cleaned)
	if err != nil {
		return rawJSON, stripped
	}
	return out, stripped
}

func walkJSONValue(v any, redactSecrets bool, stripped *int) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, elem := range val {
			if redactSecrets && isSensitiveKey(k) {
				if s, ok := elem.(string); ok {
					out[k] = Secret(s)
				} else {
					out[k] = "[redacted]"
				}
				continue
			}
			out[k] = walkJSONValue(elem, redactSecrets, stripped)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, elem := range val {
			out[i] = walkJSONValue(elem, redactSecrets, stripped)
		}
		return out
	case string:
		if replaced, ok := stripBase64String(val); ok {
			*stripped++
			return replaced
		}
		return val
	default:
		return v
	}
}

func stripBase64String(s string) (string, bool) {
	if !strings.HasPrefix(s, "data:") {
		return s, false
	}
	markerIdx := strings.Index(s, ";base64,")
	if markerIdx < 0 {
		return s, false
	}
	mime := s[len("data:"):markerIdx]
	if mime == "" {
		mime = "application/octet-stream"
	}
	b64Payload := s[markerIdx+len(";base64,"):]
	sum := sha256.Sum256([]byte(b64Payload))
	shortHash := hex.EncodeToString(sum[:6])
	return fmt.Sprintf("[base64_stripped mime=%s sha256=%s b64_bytes=%d]", mime, shortHash, len(b64Payload)), true
}

func isSensitiveKey(k string) bool {
	lower := strings.ToLower(strings.TrimSpace(k))
	for _, sub := range sensitiveKeySubstrings {
		if strings.Contains(lower, sub) {
			return true
		}
	}
	return false
}
