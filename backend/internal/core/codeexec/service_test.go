package codeexec_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/codeexec"
	"github.com/AspirinMX/yuki/pkg/id"
)

type fakeExecutor struct {
	request codeexec.Request
	result  codeexec.Result
	err     error
}

func (f *fakeExecutor) Execute(_ context.Context, in codeexec.Request) (codeexec.Result, error) {
	f.request = in
	return f.result, f.err
}

type fakeAudit struct {
	events []audit.Event
}

func (f *fakeAudit) RecordHighVolume(_ context.Context, event audit.Event) error {
	f.events = append(f.events, event)
	return nil
}

func TestExecuteValidatesAndAudits(t *testing.T) {
	executor := &fakeExecutor{result: codeexec.Result{OK: true, ResultJSON: "42"}}
	recorder := &fakeAudit{}
	svc := codeexec.NewService(executor).WithAudit(recorder)
	userID, assistantID := id.New(), id.New()

	out, err := svc.Execute(context.Background(), userID, assistantID, "return 42", "sum", 0)
	require.NoError(t, err)
	require.True(t, out.OK)
	require.Equal(t, "42", out.ResultJSON)
	require.Equal(t, codeexec.DefaultTimeout, executor.request.Timeout)
	require.NotEmpty(t, executor.request.RequestID)
	require.Len(t, recorder.events, 1)
	require.Equal(t, audit.CategoryCodeExec, recorder.events[0].Category)
	var meta map[string]any
	require.NoError(t, json.Unmarshal(recorder.events[0].Metadata, &meta))
	require.Equal(t, "sum", meta["description"])
	require.NotEmpty(t, meta["code_sha256"])
}

func TestExecuteRejectsOversizedCode(t *testing.T) {
	svc := codeexec.NewService(&fakeExecutor{})
	_, err := svc.Execute(context.Background(), id.New(), id.New(), string(make([]byte, codeexec.MaxCodeBytes+1)), "", 0)
	require.ErrorContains(t, err, "code exceeds")
}
