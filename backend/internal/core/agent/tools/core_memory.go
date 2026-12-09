package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/memory/core"
	"github.com/AspirinMX/yuki/pkg/id"
)

// NewCoreMemoryTools builds the 5 sectioned core-memory tools shared by Main Agent and Memory Curator.
func NewCoreMemoryTools(svc agent.CoreMemoryService, updatedBy string) []agent.Tool {
	if updatedBy == "" {
		updatedBy = core.UpdatedByMainAgent
	}
	return []agent.Tool{
		&cmCreateSectionTool{svc: svc, updatedBy: updatedBy},
		&cmAddEntryTool{svc: svc, updatedBy: updatedBy},
		&cmUpdateEntryTool{svc: svc, updatedBy: updatedBy},
		&cmDeleteEntryTool{svc: svc, updatedBy: updatedBy},
		&cmReadAllTool{svc: svc},
	}
}

type cmCreateSectionTool struct {
	svc       agent.CoreMemoryService
	updatedBy string
}

func (t *cmCreateSectionTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "core_memory_create_section",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description:   "Create a new logical section in the assistant's sectioned Core Memory.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"slug": {"type": "string", "description": "Short lowercase identifier, e.g. project_yuki"},
				"title": {"type": "string", "description": "Human-readable section title"},
				"description": {"type": "string"}
			},
			"required": ["slug", "title"],
			"additionalProperties": false
		}`),
	}
}

func (t *cmCreateSectionTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Slug        string `json:"slug"`
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	rID := execCtx.RunID
	step := execCtx.StepNo
	sec, err := t.svc.CreateSection(ctx, core.CreateSectionInput{
		UserID:      execCtx.UserID,
		AssistantID: execCtx.AssistantID,
		Slug:        args.Slug,
		Title:       args.Title,
		Description: args.Description,
		OriginRunID: &rID,
		OriginStep:  &step,
		UpdatedBy:   t.updatedBy,
	})
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(sec)
	return agent.ToolResult{Output: string(b)}, nil
}

type cmAddEntryTool struct {
	svc       agent.CoreMemoryService
	updatedBy string
}

func (t *cmAddEntryTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "core_memory_add_entry",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description:   "Add (or upsert by entry_key) one concise Core Memory entry under an existing section.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"section_slug": {"type": "string", "description": "Target section slug, e.g. user_profile, preferences, active_goals, constraints"},
				"entry_key": {"type": "string", "description": "Optional stable key within the section"},
				"content": {"type": "string", "description": "Concise fact, preference, goal, or constraint"}
			},
			"required": ["section_slug", "content"],
			"additionalProperties": false
		}`),
	}
}

func (t *cmAddEntryTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		SectionSlug string `json:"section_slug"`
		EntryKey    string `json:"entry_key"`
		Content     string `json:"content"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	rID := execCtx.RunID
	step := execCtx.StepNo
	entry, err := t.svc.AddEntry(ctx, core.AddEntryInput{
		UserID:      execCtx.UserID,
		AssistantID: execCtx.AssistantID,
		SectionSlug: args.SectionSlug,
		EntryKey:    args.EntryKey,
		Content:     args.Content,
		OriginRunID: &rID,
		OriginStep:  &step,
		UpdatedBy:   t.updatedBy,
	})
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(entry)
	return agent.ToolResult{Output: string(b)}, nil
}

type cmUpdateEntryTool struct {
	svc       agent.CoreMemoryService
	updatedBy string
}

func (t *cmUpdateEntryTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "core_memory_update_entry",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description:   "Update the content of an existing Core Memory entry by entry_id.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"entry_id": {"type": "string", "description": "UUID of the entry to update"},
				"content": {"type": "string", "description": "New concise content"}
			},
			"required": ["entry_id", "content"],
			"additionalProperties": false
		}`),
	}
}

func (t *cmUpdateEntryTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		EntryID string `json:"entry_id"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	eid, err := id.Parse(args.EntryID)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	rID := execCtx.RunID
	step := execCtx.StepNo
	entry, err := t.svc.UpdateEntry(ctx, core.UpdateEntryInput{
		UserID:      execCtx.UserID,
		AssistantID: execCtx.AssistantID,
		EntryID:     eid,
		Content:     args.Content,
		OriginRunID: &rID,
		OriginStep:  &step,
		UpdatedBy:   t.updatedBy,
	})
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(entry)
	return agent.ToolResult{Output: string(b)}, nil
}

type cmDeleteEntryTool struct {
	svc       agent.CoreMemoryService
	updatedBy string
}

func (t *cmDeleteEntryTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "core_memory_delete_entry",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description:   "Delete an obsolete Core Memory entry by entry_id.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"entry_id": {"type": "string", "description": "UUID of the entry to delete"}
			},
			"required": ["entry_id"],
			"additionalProperties": false
		}`),
	}
}

func (t *cmDeleteEntryTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		EntryID string `json:"entry_id"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	eid, err := id.Parse(args.EntryID)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	rID := execCtx.RunID
	step := execCtx.StepNo
	if err := t.svc.DeleteEntry(ctx, core.DeleteEntryInput{
		UserID:      execCtx.UserID,
		AssistantID: execCtx.AssistantID,
		EntryID:     eid,
		OriginRunID: &rID,
		OriginStep:  &step,
		UpdatedBy:   t.updatedBy,
	}); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	return agent.ToolResult{Output: `{"ok":true}`}, nil
}

type cmReadAllTool struct {
	svc agent.CoreMemoryService
}

func (t *cmReadAllTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "core_memory_read_all",
		ProgramAccess: agent.ProgramRead,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description:   "Read the complete sectioned Core Memory tree on demand when you need to inspect or reconcile all entries.",
		Parameters:    json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}
}

func (t *cmReadAllTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	tree, err := t.svc.GetTree(ctx, execCtx.UserID, execCtx.AssistantID)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(tree)
	return agent.ToolResult{Output: string(b)}, nil
}
