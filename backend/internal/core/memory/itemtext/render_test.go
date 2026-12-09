package itemtext_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/memory/itemtext"
)

func TestReasoningSummaryIsReadableButNeverSearchable(t *testing.T) {
	payload := []byte("{\"type\":\"reasoning\",\"summary\":[{\"type\":\"summary_text\",\"text\":\"checked the database\"}],\"encrypted_content\":\"ciphertext\"}")
	require.Empty(t, itemtext.SearchText("reasoning", payload))
	summary := itemtext.ForSummary("reasoning", payload)
	require.Contains(t, summary, "checked the database")
	require.NotContains(t, summary, "ciphertext")
}

func TestFunctionCallAndOutputSearchText(t *testing.T) {
	call := []byte("{\"type\":\"function_call\",\"name\":\"shell_exec\",\"arguments\":\"{\\\"cmd\\\":\\\"go test ./...\\\"}\"}")
	require.Contains(t, itemtext.SearchText("function_call", call), "shell_exec")
	require.Contains(t, itemtext.SearchText("function_call", call), "go test")
	output := []byte("{\"type\":\"function_call_output\",\"call_id\":\"c1\",\"output\":\"FAIL: TestFoo\"}")
	require.Equal(t, "FAIL: TestFoo", itemtext.SearchText("function_call_output", output))
}

func TestMessageAttachmentReference(t *testing.T) {
	payload := []byte("{\"type\":\"message\",\"role\":\"user\",\"content\":[{\"type\":\"input_text\",\"text\":\"look\"},{\"type\":\"input_image\",\"filename\":\"a.png\",\"mime_type\":\"image/png\"}]}")
	text := itemtext.SearchText("user_message", payload)
	require.Contains(t, text, "look")
	require.Contains(t, text, "a.png")
}
