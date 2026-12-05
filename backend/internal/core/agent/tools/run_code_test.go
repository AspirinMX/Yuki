package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/codeexec"
)

type fakeRunCodeExecutor struct {
	result codeexec.Result
}

func (f *fakeRunCodeExecutor) Execute(_ context.Context, _ codeexec.Request) (codeexec.Result, error) {
	return f.result, nil
}

func TestRunCodeEmbedsResultJSON(t *testing.T) {
	svc := codeexec.NewService(&fakeRunCodeExecutor{result: codeexec.Result{
		OK:         true,
		ResultJSON: `{"sum":3}`,
		Logs:       []string{"[log] ok"},
		DurationMS: 4,
	}})
	tool := NewRunCodeTool(svc)
	out, err := tool.Execute(context.Background(), agent.ToolExecContext{
		UserID:      uuid.New(),
		AssistantID: uuid.New(),
	}, json.RawMessage(`{"code":"return 3","timeout_ms":1000}`))
	require.NoError(t, err)
	require.False(t, out.IsError)
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(out.Output), &payload))
	result, ok := payload["result"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, float64(3), result["sum"])
}
