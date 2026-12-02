package redact_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/pkg/redact"
)

func TestSanitizeAuditJSONStripsBase64AndRedactsSecrets(t *testing.T) {
	raw := []byte(`{
		"model": "gpt-6.2-astra",
		"api_key": "sk-live-secret-1234567890",
		"input": [
			{
				"type": "message",
				"role": "user",
				"content": [
					{"type": "input_text", "text": "check screenshot and pdf"},
					{"type": "input_image", "image_url": "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAE="},
					{"type": "input_file", "filename": "a.pdf", "file_data": "data:application/pdf;base64,JVBERi0xLjQK"}
				]
			}
		]
	}`)

	clean, stripped := redact.SanitizeAuditJSON(raw)
	require.Equal(t, 2, stripped)
	s := string(clean)
	require.NotContains(t, s, "iVBORw0KGgo")
	require.NotContains(t, s, "JVBERi0xLjQK")
	require.NotContains(t, s, "sk-live-secret-1234567890")
	require.Contains(t, s, "[base64_stripped mime=image/png")
	require.Contains(t, s, "[base64_stripped mime=application/pdf")
	require.Contains(t, s, "sk-l****90")
	require.Contains(t, s, "check screenshot and pdf")
}
