package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/codeexec"
)

func (e *Engine) runProgramStep(ctx context.Context, assembled AssembledContext, in StepInput, req LLMRequest, tools map[string]Tool, plan *ProgramPlan, mode PTCMode, compacted bool, rem ReminderBuildResult, recentGoal string, heartbeat func()) (stepExecutionResult, error) {
	bindings := make(map[string]bool)
	var catalog strings.Builder
	var direct []ToolSpec
	for _, spec := range req.Tools {
		if mode == PTCMixed || spec.Name == "run_code" {
			direct = append(direct, spec)
		}
		access := spec.ProgramAccess
		if spec.Name == "run_code" || access == "" {
			continue
		}
		if mcpTool, ok := tools[spec.Name].(*mcpDynamicTool); ok && !slices.Contains(assembled.Assistant.ToolConfig.MCPIDs, mcpTool.srv.ID) {
			continue
		}
		bindings[spec.Name] = access == ProgramRead
		var schema bytes.Buffer
		if err := json.Compact(&schema, spec.Parameters); err == nil {
			fmt.Fprintf(&catalog, "\n- tools.%s(args) %s %s", spec.Name, strings.Join(strings.Fields(spec.Description), " "), schema.String())
		}
	}

	if plan == nil {
		req.Tools = direct
		req.Instructions += "\n\nUse run_code to combine calls to the tools listed below in JavaScript. " +
			"Call them with await tools.name(args). Successful calls return parsed JSON or plain text. Failures reject the promise. " +
			"Use Promise.all for independent reads and await writes. Use export default to return the data needed for your next step. Console logs are omitted. " +
			"To communicate with the user, call tools.send_message explicitly. Available program tools and argument schemas:" + catalog.String()
		resp, err := e.llm.StreamResponse(ctx, req, nil, heartbeat)
		if err != nil {
			return stepExecutionResult{}, err
		}
		// Persist only lightweight context items. UserLLMItems may carry Base64 images.
		rem.UserLLMItems = nil
		saved, err := e.programJournal.SaveProgramPlan(ctx, in, ProgramPlan{
			Mode: mode, Epoch: assembled.Epoch, Compacted: compacted, RecentGoal: recentGoal, Response: resp, Reminder: rem,
		})
		if err != nil {
			return stepExecutionResult{}, err
		}
		plan = &saved
	}
	if plan.Completed != nil {
		return stepExecutionResult{Plan: plan}, nil
	}
	if plan.Epoch != assembled.Epoch || plan.Mode != mode {
		return stepExecutionResult{}, errors.New("program step configuration changed before execution")
	}

	result := stepExecutionResult{Response: plan.Response, Plan: plan, ToolCallByID: make(map[string]uuid.UUID)}
	for index, item := range plan.Response.OutputItems {
		if item.Type != "function_call" {
			continue
		}
		providerID := item.CallID
		if providerID == "" {
			providerID = item.ID
		}
		if _, duplicate := result.ToolCallByID[providerID]; duplicate || providerID == "" {
			return stepExecutionResult{}, errors.New("invalid provider tool call ID in program step")
		}
		callID := uuid.NewSHA1(in.RunID, fmt.Appendf(nil, "step:%d:call:%d", in.StepNo, index))
		scope := toolScope(assembled, in.RunID, in.StepNo, callID)
		rec := newJournalCall(scope, item.Name, json.RawMessage(item.Arguments), e.nowFunc())
		rec.ProviderCallID = providerID
		tool := tools[item.Name]
		if mode == PTCOnly && item.Name != "run_code" {
			tool = nil
		}
		var program *programInvocation
		if item.Name == "run_code" {
			program = &programInvocation{bindings: bindings, tools: tools}
		}
		saved, err := e.executeJournaledTool(ctx, scope, rec, tool, plan.RecentGoal, program)
		if err != nil {
			return stepExecutionResult{}, err
		}
		result.ToolOutputs = append(result.ToolOutputs, LLMInputItem{Type: "function_call_output", CallID: providerID, Output: saved.OutputContent})
		result.ToolCallByID[providerID] = callID
		result.InspectAssets = append(result.InspectAssets, saved.InspectAssets...)
	}
	return result, nil
}

type programInvocation struct {
	bindings map[string]bool
	tools    map[string]Tool
}

func (e *Engine) executeJournaledTool(ctx context.Context, scope ToolExecContext, rec ToolCallRecord, tool Tool, goal string, program *programInvocation) (ToolCallRecord, error) {
	previous, index, err := e.programJournal.ReserveToolCall(ctx, rec)
	if err != nil {
		return ToolCallRecord{}, fmt.Errorf("reserve %s: %w", rec.ToolName, err)
	}
	if previous != nil {
		if previous.Status == "running" || previous.Status == "outcome_unknown" {
			return ToolCallRecord{}, fmt.Errorf("outcome of previous %s call %s is unknown", rec.ToolName, rec.ID)
		}
		return *previous, nil
	}

	var assets []InspectAssetRef
	if program != nil {
		var assetsMu sync.Mutex
		programCtx, abort := context.WithCancelCause(ctx)
		defer abort(nil)
		ctx = programCtx
		scope.Program = &codeexec.Program{
			Tools: program.bindings,
			Call: func(ctx context.Context, index uint32, name string, args json.RawMessage) (json.RawMessage, error) {
				if _, allowed := program.bindings[name]; !allowed || index == 0 || index > codeexec.MaxProgramCalls {
					return nil, fmt.Errorf("tool %q is unavailable to this program", name)
				}
				childScope := scope
				childScope.ToolCallID = uuid.NewSHA1(rec.ID, fmt.Appendf(nil, "call:%d", index))
				childScope.Program = nil
				child := newJournalCall(childScope, name, args, e.nowFunc())
				child.ParentToolCallID = &scope.ToolCallID
				child.ProgramCallIndex = &index
				saved, err := e.executeJournaledTool(ctx, childScope, child, program.tools[name], goal, nil)
				if err != nil {
					abort(err)
					return nil, err
				}
				if saved.Status != "succeeded" {
					return nil, fmt.Errorf("%s %s: %s", name, saved.Status, saved.OutputContent)
				}
				if len(saved.InspectAssets) > 0 {
					assetsMu.Lock()
					assets = append(assets, saved.InspectAssets...)
					assetsMu.Unlock()
				}
				if json.Valid([]byte(saved.OutputContent)) {
					return json.RawMessage(saved.OutputContent), nil
				}
				return json.Marshal(saved.OutputContent)
			},
		}
	}
	if rec.ToolName == "send_message" && !scope.SuggestDesktopEntry && e.hasPendingSandboxActivity(ctx, scope.UserID, scope.RunID) {
		scope.SuggestDesktopEntry = true
	}
	out := e.executeTool(ctx, scope, &rec, tool, goal, string(rec.Arguments), func() int { return index }, true)
	rec.InspectAssets = append(assets, out.InspectAssets...)
	// A cancelled Temporal/RPC context must not prevent writing the tool outcome.
	storeCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	if err := e.programJournal.CompleteToolCall(storeCtx, rec); err != nil {
		return ToolCallRecord{}, fmt.Errorf("persist %s result: %w", rec.ToolName, err)
	}
	if rec.Status == "outcome_unknown" {
		return ToolCallRecord{}, fmt.Errorf("outcome of %s is unknown: %w", rec.ToolName, context.Cause(ctx))
	}
	return rec, nil
}

func newJournalCall(scope ToolExecContext, name string, args json.RawMessage, now time.Time) ToolCallRecord {
	if !json.Valid(args) {
		args, _ = json.Marshal(string(args))
	}
	return ToolCallRecord{
		ID: scope.ToolCallID, UserID: scope.UserID, AssistantID: scope.AssistantID, RunID: &scope.RunID,
		Epoch: scope.Epoch, StepNo: scope.StepNo, ToolName: name, Arguments: args,
		Status: "running", ReviewDecision: "skipped", StartedAt: now.UTC(),
	}
}

func toolScope(assembled AssembledContext, runID uuid.UUID, stepNo int, callID uuid.UUID) ToolExecContext {
	return ToolExecContext{
		UserID: assembled.Assistant.UserID, AssistantID: assembled.Assistant.ID, RunID: runID,
		Epoch: assembled.Epoch, StepNo: stepNo, ToolCallID: callID, Assistant: assembled.Assistant,
	}
}

func validateToolArguments(spec ToolSpec, raw json.RawMessage) error {
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil || args == nil {
		return fmt.Errorf("%s expects a JSON object", spec.Name)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(spec.Parameters, &schema); err != nil {
		return fmt.Errorf("invalid argument schema for %s: %w", spec.Name, err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return fmt.Errorf("cannot resolve argument schema for %s: %w", spec.Name, err)
	}
	if err := resolved.Validate(args); err != nil {
		return fmt.Errorf("invalid arguments to %s: %w", spec.Name, err)
	}
	return nil
}
