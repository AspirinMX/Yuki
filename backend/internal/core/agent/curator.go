package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/dot/internal/core/domain"
	"github.com/AspirinMX/dot/internal/core/memory/working"
	"github.com/AspirinMX/dot/pkg/id"
)

const curatorSystemPrompt = `You are the dedicated Working Memory Curator Agent for a personal assistant.
Review the latest conversation messages alongside the assistant's current sectioned working memory.
Only call working memory tools when there are genuinely durable user facts, preferences, active goals, or constraints worth adding, updating, or deleting.
If nothing durable changed, make NO tool calls and conclude briefly.
Keep entries concise, factual, and non-duplicated.`

// MemoryCurator inspects completed turns asynchronously and updates sectioned working memory
// via the standard working_memory_* tools (attributed to updated_by="memory_curator").
type MemoryCurator struct {
	llm     LLMClient
	chat    ChatService
	working WorkingMemoryService
	tools   []Tool
	model   string
	effort  domain.ReasoningEffort
}

// NewMemoryCurator constructs the asynchronous Working Memory Curator Agent.
func NewMemoryCurator(
	llm LLMClient,
	chatSvc ChatService,
	wm WorkingMemoryService,
	curatorTools []Tool,
	model string,
	effort domain.ReasoningEffort,
) *MemoryCurator {
	if model == "" {
		model = domain.DefaultModelName
	}
	if effort == "" {
		effort = domain.ReasoningLow
	}
	return &MemoryCurator{
		llm:     llm,
		chat:    chatSvc,
		working: wm,
		tools:   curatorTools,
		model:   model,
		effort:  effort,
	}
}

// CurateAfterRun runs one lightweight curation pass after a main Agent Loop turn completes.
func (c *MemoryCurator) CurateAfterRun(ctx context.Context, userID, assistantID, runID uuid.UUID) error {
	if c == nil || c.llm == nil || c.working == nil || c.chat == nil {
		return nil
	}
	asst, err := c.chat.GetAssistant(ctx, userID, assistantID)
	if err != nil {
		return err
	}
	if asst.LastSeq == 0 {
		return nil
	}

	fromSeq := max(int64(1), asst.LastSeq-12)
	recentMsgs, err := c.chat.ListMessagesRange(ctx, userID, assistantID, fromSeq, asst.LastSeq, 20)
	if err != nil || len(recentMsgs) == 0 {
		return err
	}

	tree, err := c.working.GetTree(ctx, userID, assistantID)
	if err != nil {
		return err
	}

	var sb strings.Builder
	sb.WriteString("=== Current Working Memory ===\n")
	baseline := c.working.RenderBaselineSnapshot(tree)
	if baseline == "" {
		sb.WriteString("(empty — available sections: ")
		slugs := make([]string, 0, len(tree.Sections))
		for _, s := range tree.Sections {
			slugs = append(slugs, s.Slug)
		}
		sb.WriteString(strings.Join(slugs, ", "))
		sb.WriteString(")\n")
	} else {
		sb.WriteString(baseline)
		sb.WriteString("\n")
	}
	sb.WriteString("\n=== Recent Messages ===\n")
	for _, m := range recentMsgs {
		sb.WriteString(fmt.Sprintf("[seq=%d role=%s]: %s\n", m.Seq, m.Role, m.ContentText))
	}

	toolMap := make(map[string]Tool, len(c.tools))
	specs := make([]ToolSpec, 0, len(c.tools))
	for _, t := range c.tools {
		spec := t.Spec()
		toolMap[spec.Name] = t
		specs = append(specs, spec)
	}

	resp, err := c.llm.StreamResponse(ctx, LLMRequest{
		Model:        c.model,
		Instructions: curatorSystemPrompt,
		Input: []LLMInputItem{
			{
				Type: "message",
				Role: "user",
				Content: []ContentPart{
					{Type: "input_text", Text: sb.String()},
				},
			},
		},
		Tools:             specs,
		MaxOutputTokens:   2048,
		ReasoningEffort:   c.effort,
		PromptCacheKey:    fmt.Sprintf("u:%s:a:%s:curator", userID.String(), assistantID.String()),
		ParallelToolCalls: true,
	}, nil, nil)
	if err != nil {
		return fmt.Errorf("curator llm call: %w", err)
	}

	// Execute all working_memory_* mutations requested by the Curator Agent.
	for _, item := range resp.OutputItems {
		if item.Type != "function_call" {
			continue
		}
		tool, ok := toolMap[item.Name]
		if !ok {
			continue
		}
		rawArgs := json.RawMessage(item.Arguments)
		if !json.Valid(rawArgs) {
			continue
		}
		_, _ = tool.Execute(ctx, ToolExecContext{
			UserID:      userID,
			AssistantID: assistantID,
			RunID:       runID,
			Epoch:       asst.CurrentEpoch,
			StepNo:      0,
			ToolCallID:  id.New(),
			Assistant:   asst,
		}, rawArgs)
	}
	return nil
}

// Compile-time check ensuring working package stays cleanly referenced.
var _ = working.UpdatedByMemoryCurator
