package tools

import (
	"context"
	"encoding/json"
	"time"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/codeexec"
)

type runCodeTool struct {
	svc *codeexec.Service
}

// NewRunCodeTool builds the sandboxed JavaScript execution tool.
func NewRunCodeTool(svc *codeexec.Service) agent.Tool {
	return &runCodeTool{svc: svc}
}

func (t *runCodeTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:   "run_code",
		Source: "codeexec",
		Risk:   agent.RiskSafe,
		Description: "Run a JavaScript ES module in an isolated Deno/V8 sandbox. Use export default for the JSON result and console.log for diagnostics. " +
			"Standard import and await work, including Web Crypto, TextEncoder and TextDecoder. " +
			"Import node:crypto, node:buffer, node:util, node:url or node:zlib by their standard names. " +
			"Bundled packages: lodash, date-fns, decimal.js, fast-xml-parser, papaparse, semver, smol-toml, yaml and zod. " +
			"Only bundled modules can be imported. Network, filesystem, environment and subprocess access are denied.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"code": {"type": "string", "maxLength": 131072, "description": "JavaScript ES module. Use export default for the result."},
				"description": {"type": "string", "maxLength": 512, "description": "Short description for the execution audit trail."},
				"timeout_ms": {"type": "integer", "minimum": 100, "maximum": 30000, "description": "Execution timeout; defaults to 30 seconds."}
			},
			"required": ["code"],
			"additionalProperties": false
		}`),
	}
}

func (t *runCodeTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, raw json.RawMessage) (agent.ToolResult, error) {
	fail := func(err error) (agent.ToolResult, error) {
		body, _ := json.Marshal(map[string]string{"error": err.Error()})
		return agent.ToolResult{Output: string(body), IsError: true}, nil
	}
	var in struct {
		Code        string `json:"code"`
		Description string `json:"description"`
		TimeoutMS   int    `json:"timeout_ms"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return fail(err)
	}
	timeout := time.Duration(in.TimeoutMS) * time.Millisecond
	var res codeexec.Result
	var err error
	if execCtx.Program == nil {
		res, err = t.svc.Execute(ctx, execCtx.UserID, execCtx.AssistantID, in.Code, in.Description, timeout)
	} else {
		res, err = t.svc.ExecuteProgram(ctx, execCtx.UserID, execCtx.AssistantID, in.Code, in.Description, timeout, *execCtx.Program)
	}
	if err != nil {
		return fail(err)
	}
	payload := map[string]any{
		"ok":              res.OK,
		"duration_ms":     res.DurationMS,
		"timed_out":       res.TimedOut,
		"memory_exceeded": res.MemoryExceeded,
	}
	if execCtx.Program == nil && len(res.Logs) > 0 {
		payload["logs"] = res.Logs
	}
	if json.Valid([]byte(res.ResultJSON)) {
		payload["result"] = json.RawMessage(res.ResultJSON)
	} else {
		payload["result_json"] = res.ResultJSON
	}
	if res.Error != "" {
		payload["error"] = res.Error
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fail(err)
	}
	if !res.OK {
		return agent.ToolResult{Output: string(body), IsError: true}, nil
	}
	return agent.ToolResult{Output: string(body)}, nil
}
