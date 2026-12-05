package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/sandbox"
	"github.com/AspirinMX/yuki/pkg/id"
)

// NewSandboxTools builds the 10 cohesive cloud sandbox tools backed by CubeSandbox + yuki-sandboxd.
func NewSandboxTools(svc agent.SandboxService) []agent.Tool {
	if svc == nil {
		return nil
	}
	return []agent.Tool{
		&sbxShellOpenTool{svc: svc},
		&sbxShellExecTool{svc: svc},
		&sbxShellPollTool{svc: svc},
		&sbxShellInteractTool{svc: svc},
		&sbxFileReadTool{svc: svc},
		&sbxFileListTool{svc: svc},
		&sbxFileWriteTool{svc: svc},
		&sbxFileEditTool{svc: svc},
		&sbxFileImportTool{svc: svc},
		&sbxFileExportTool{svc: svc},
	}
}

type sbxShellOpenTool struct{ svc agent.SandboxService }

func (t *sbxShellOpenTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:        "sandbox_shell_open",
		Risk:        agent.RiskSafe,
		Source:      "sandbox",
		Description: "Open a new persistent reusable bash PTY shell session inside the isolated cloud sandbox (preserves cwd, env, venv/nvm across commands).",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"cwd": {"type": "string", "description": "Optional initial working directory inside /workspace"},
				"env": {"type": "object", "additionalProperties": {"type": "string"}}
			},
			"additionalProperties": false
		}`),
	}
}

func (t *sbxShellOpenTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Cwd string            `json:"cwd"`
		Env map[string]string `json:"env"`
	}
	_ = json.Unmarshal(rawArgs, &args)
	res, err := t.svc.OpenShell(ctx, execCtx.UserID, execCtx.AssistantID, args.Cwd, args.Env)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(res)
	return agent.ToolResult{Output: string(b)}, nil
}

type sbxShellExecTool struct{ svc agent.SandboxService }

func (t *sbxShellExecTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:   "sandbox_shell_exec",
		Risk:   agent.RiskSafe,
		Source: "sandbox",
		Description: "Execute a shell command inside a reusable sandbox session (auto-opens a session if session_id is omitted). " +
			"Supports mode='sync' (auto-downgrades to async on timeout without killing) or mode='async'.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"session_id": {"type": "string", "description": "Existing shell session_id to reuse (optional)"},
				"command": {"type": "string", "description": "Shell command or multiline script to execute"},
				"mode": {"type": "string", "enum": ["sync", "async"]},
				"timeout_ms": {"type": "integer", "minimum": 100, "maximum": 120000}
			},
			"required": ["command"],
			"additionalProperties": false
		}`),
	}
}

func (t *sbxShellExecTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args sandbox.ShellExecInput
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	res, err := t.svc.ExecShell(ctx, execCtx.UserID, execCtx.AssistantID, args)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(res)
	return agent.ToolResult{Output: string(b)}, nil
}

type sbxShellPollTool struct{ svc agent.SandboxService }

func (t *sbxShellPollTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:        "sandbox_shell_poll",
		Risk:        agent.RiskSafe,
		Source:      "sandbox",
		Description: "Long-poll incremental output and completion status from a running async sandbox shell session.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"session_id": {"type": "string"},
				"offset": {"type": "integer", "minimum": 0},
				"wait_ms": {"type": "integer", "minimum": 0, "maximum": 30000}
			},
			"required": ["session_id"],
			"additionalProperties": false
		}`),
	}
}

func (t *sbxShellPollTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		SessionID string `json:"session_id"`
		Offset    int64  `json:"offset"`
		WaitMS    int    `json:"wait_ms"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	res, err := t.svc.PollShell(ctx, execCtx.UserID, execCtx.AssistantID, args.SessionID, args.Offset, args.WaitMS)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(res)
	return agent.ToolResult{Output: string(b)}, nil
}

type sbxShellInteractTool struct{ svc agent.SandboxService }

func (t *sbxShellInteractTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:        "sandbox_shell_interact",
		Risk:        agent.RiskSafe,
		Source:      "sandbox",
		Description: "Send interactive stdin text, send a POSIX signal (SIGINT/SIGTERM/SIGKILL) to the session process group, or close a shell session.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"session_id": {"type": "string"},
				"input": {"type": "string"},
				"signal": {"type": "string", "enum": ["SIGINT", "SIGTERM", "SIGKILL"]},
				"close": {"type": "boolean"}
			},
			"required": ["session_id"],
			"additionalProperties": false
		}`),
	}
}

func (t *sbxShellInteractTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		SessionID string `json:"session_id"`
		Input     string `json:"input"`
		Signal    string `json:"signal"`
		Close     bool   `json:"close"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	if err := t.svc.InteractShell(ctx, execCtx.UserID, execCtx.AssistantID, args.SessionID, args.Input, args.Signal, args.Close); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	return agent.ToolResult{Output: `{"ok":true}`}, nil
}

type sbxFileReadTool struct{ svc agent.SandboxService }

func (t *sbxFileReadTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "sandbox_file_read",
		ProgramAccess: agent.ProgramRead,
		Risk:          agent.RiskSafe,
		Source:        "sandbox",
		Description:   "Read a UTF-8 file from the sandbox /workspace with optional 1-based line range and full-file SHA-256.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"path": {"type": "string"},
				"start_line": {"type": "integer", "minimum": 1},
				"end_line": {"type": "integer", "minimum": 1}
			},
			"required": ["path"],
			"additionalProperties": false
		}`),
	}
}

func (t *sbxFileReadTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Path      string `json:"path"`
		StartLine int    `json:"start_line"`
		EndLine   int    `json:"end_line"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	res, err := t.svc.ReadFile(ctx, execCtx.UserID, execCtx.AssistantID, args.Path, args.StartLine, args.EndLine)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(res)
	return agent.ToolResult{Output: string(b)}, nil
}

type sbxFileListTool struct{ svc agent.SandboxService }

func (t *sbxFileListTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "sandbox_file_list",
		ProgramAccess: agent.ProgramRead,
		Risk:          agent.RiskSafe,
		Source:        "sandbox",
		Description:   "List files and directories inside the sandbox /workspace with optional glob filter.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"path": {"type": "string"},
				"glob": {"type": "string"}
			},
			"additionalProperties": false
		}`),
	}
}

func (t *sbxFileListTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Path string `json:"path"`
		Glob string `json:"glob"`
	}
	_ = json.Unmarshal(rawArgs, &args)
	res, err := t.svc.ListFiles(ctx, execCtx.UserID, execCtx.AssistantID, args.Path, args.Glob)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(res)
	return agent.ToolResult{Output: string(b)}, nil
}

func containsBinaryText(s string) bool {
	return !utf8.ValidString(s) || strings.ContainsRune(s, '\x00')
}

type sbxFileWriteTool struct{ svc agent.SandboxService }

func (t *sbxFileWriteTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "sandbox_file_write",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "sandbox",
		Description:   "Create or atomically overwrite a file inside the sandbox /workspace.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"path": {"type": "string"},
				"content": {"type": "string"}
			},
			"required": ["path", "content"],
			"additionalProperties": false
		}`),
	}
}

func (t *sbxFileWriteTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	if containsBinaryText(args.Content) {
		return agent.ToolResult{IsError: true, Output: `{"error":"sandbox_file_write accepts UTF-8 text only; use sandbox_file_import for binary files"}`}, nil
	}
	res, err := t.svc.WriteFile(ctx, execCtx.UserID, execCtx.AssistantID, args.Path, args.Content)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(res)
	return agent.ToolResult{Output: string(b)}, nil
}

type sbxFileEditTool struct{ svc agent.SandboxService }

func (t *sbxFileEditTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "sandbox_file_edit",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "sandbox",
		Description:   "Apply exact unique search-and-replace edits to a file in the sandbox /workspace (supports optional expected_sha256 optimistic lock).",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"path": {"type": "string"},
				"edits": {
					"type": "array",
					"minItems": 1,
					"items": {
						"type": "object",
						"properties": {
							"old_text": {"type": "string"},
							"new_text": {"type": "string"}
						},
						"required": ["old_text", "new_text"],
						"additionalProperties": false
					}
				},
				"expected_sha256": {"type": "string"}
			},
			"required": ["path", "edits"],
			"additionalProperties": false
		}`),
	}
}

func (t *sbxFileEditTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Path           string             `json:"path"`
		Edits          []sandbox.TextEdit `json:"edits"`
		ExpectedSHA256 string             `json:"expected_sha256"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	for _, edit := range args.Edits {
		if containsBinaryText(edit.OldText) || containsBinaryText(edit.NewText) {
			return agent.ToolResult{IsError: true, Output: `{"error":"sandbox_file_edit accepts UTF-8 text only; use sandbox_file_import/export for binary files"}`}, nil
		}
	}
	res, err := t.svc.EditFile(ctx, execCtx.UserID, execCtx.AssistantID, args.Path, args.Edits, args.ExpectedSHA256)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(res)
	return agent.ToolResult{Output: string(b)}, nil
}

type sbxFileImportTool struct{ svc agent.SandboxService }

func (t *sbxFileImportTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "sandbox_file_import",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "sandbox",
		Description:   "Securely import a user-owned RustFS file (by asset_id) into the sandbox /workspace via short-lived presigned URL.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"asset_id": {"type": "string", "description": "UUID of the user's RustFS media asset"},
				"target_path": {"type": "string", "description": "Destination path inside /workspace"}
			},
			"required": ["asset_id"],
			"additionalProperties": false
		}`),
	}
}

func (t *sbxFileImportTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		AssetID    string `json:"asset_id"`
		TargetPath string `json:"target_path"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	aid, err := id.Parse(args.AssetID)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	res, err := t.svc.ImportAssetToSandbox(ctx, execCtx.UserID, execCtx.AssistantID, aid, args.TargetPath)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(res)
	return agent.ToolResult{Output: string(b)}, nil
}

type sbxFileExportTool struct{ svc agent.SandboxService }

func (t *sbxFileExportTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "sandbox_file_export",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "sandbox",
		Description:   "Export a file generated inside the sandbox /workspace to RustFS and return its new asset_id (which can be sent to the user via send_message).",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"source_path": {"type": "string", "description": "Path inside /workspace to export"},
				"filename": {"type": "string", "description": "Optional filename for the exported asset"}
			},
			"required": ["source_path"],
			"additionalProperties": false
		}`),
	}
}

func (t *sbxFileExportTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		SourcePath string `json:"source_path"`
		Filename   string `json:"filename"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	res, err := t.svc.ExportFileFromSandbox(ctx, execCtx.UserID, execCtx.AssistantID, args.SourcePath, args.Filename)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(res)
	return agent.ToolResult{Output: string(b)}, nil
}
