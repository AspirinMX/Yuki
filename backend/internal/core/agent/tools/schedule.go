package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/pkg/id"
)

// NewScheduleTools builds built-in schedule_create, schedule_list, and schedule_delete tools.
func NewScheduleTools(chatSvc agent.ChatService) []agent.Tool {
	return []agent.Tool{
		&scheduleCreateTool{chat: chatSvc},
		&scheduleListTool{chat: chatSvc},
		&scheduleDeleteTool{chat: chatSvc},
	}
}

type scheduleCreateTool struct {
	chat agent.ChatService
}

func (t *scheduleCreateTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "schedule_create",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description:   "Create a recurring cron, fixed-interval, or one-shot reminder/proactive task for this assistant (backed by Temporal Schedules).",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"name": {"type": "string", "description": "Short descriptive schedule name"},
				"schedule_type": {"type": "string", "enum": ["cron", "once", "interval"]},
				"cron_expr": {"type": "string", "description": "Standard 5-field cron expression when schedule_type=cron"},
				"interval_minutes": {"type": "integer", "minimum": 10, "maximum": 43200, "description": "Repeat every N minutes when schedule_type=interval (minimum 10, maximum 43200)"},
				"run_at": {"type": "string", "description": "RFC3339 timestamp when schedule_type=once"},
				"timezone": {"type": "string", "description": "IANA timezone, e.g. Asia/Shanghai"},
				"prompt_payload": {"type": "string", "description": "Instruction delivered in <system-reminder> when due"}
			},
			"required": ["name", "schedule_type", "prompt_payload"],
			"additionalProperties": false
		}`),
	}
}

func (t *scheduleCreateTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		Name            string `json:"name"`
		ScheduleType    string `json:"schedule_type"`
		CronExpr        string `json:"cron_expr"`
		IntervalMinutes *int   `json:"interval_minutes"`
		RunAt           string `json:"run_at"`
		Timezone        string `json:"timezone"`
		PromptPayload   string `json:"prompt_payload"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	var runAtPtr *time.Time
	if args.RunAt != "" {
		parsed, err := time.Parse(time.RFC3339, args.RunAt)
		if err != nil {
			return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid RFC3339 run_at: %v"}`, err)}, nil
		}
		runAtPtr = &parsed
	}
	sched, err := t.chat.CreateSchedule(ctx, execCtx.UserID, execCtx.AssistantID, chat.CreateScheduleInput{
		Name:            args.Name,
		ScheduleType:    args.ScheduleType,
		CronExpr:        args.CronExpr,
		IntervalMinutes: args.IntervalMinutes,
		RunAt:           runAtPtr,
		Timezone:        args.Timezone,
		PromptPayload:   args.PromptPayload,
	})
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(sched)
	return agent.ToolResult{Output: string(b)}, nil
}

type scheduleListTool struct {
	chat agent.ChatService
}

func (t *scheduleListTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "schedule_list",
		ProgramAccess: agent.ProgramRead,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description:   "List all active and paused schedules configured for this assistant.",
		Parameters:    json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}
}

func (t *scheduleListTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	list, err := t.chat.ListSchedules(ctx, execCtx.UserID, execCtx.AssistantID)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	b, _ := json.Marshal(map[string]any{"schedules": list})
	return agent.ToolResult{Output: string(b)}, nil
}

type scheduleDeleteTool struct {
	chat agent.ChatService
}

func (t *scheduleDeleteTool) Spec() agent.ToolSpec {
	return agent.ToolSpec{
		Name:          "schedule_delete",
		ProgramAccess: agent.ProgramSerial,
		Risk:          agent.RiskSafe,
		Source:        "builtin",
		Description:   "Delete an existing schedule by schedule_id.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"schedule_id": {"type": "string", "description": "UUID of the schedule to remove"}
			},
			"required": ["schedule_id"],
			"additionalProperties": false
		}`),
	}
}

func (t *scheduleDeleteTool) Execute(ctx context.Context, execCtx agent.ToolExecContext, rawArgs json.RawMessage) (agent.ToolResult, error) {
	var args struct {
		ScheduleID string `json:"schedule_id"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":"invalid args: %v"}`, err)}, nil
	}
	sid, err := id.Parse(args.ScheduleID)
	if err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	if err := t.chat.DeleteSchedule(ctx, execCtx.UserID, sid); err != nil {
		return agent.ToolResult{IsError: true, Output: fmt.Sprintf(`{"error":%q}`, err.Error())}, nil
	}
	return agent.ToolResult{Output: `{"ok":true}`}, nil
}
