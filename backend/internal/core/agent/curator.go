package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/AspirinMX/dot/internal/core/domain"
	"github.com/AspirinMX/dot/internal/core/memory/episodic"
	"github.com/AspirinMX/dot/internal/core/memory/working"
	"github.com/AspirinMX/dot/pkg/id"
)

const curatorSystemPrompt = `You are the dedicated Memory Curator Agent for a personal assistant.
Review the latest conversation messages alongside:
1. Current sectioned Working Memory (L1 hot notepad for active tasks, preferences, constraints),
2. Existing Episodic Memory tags & closely related active Episodic Memories (L2 long-term facts, decisions, experiences).

Guidelines:
- Use working_memory_* tools ONLY for durable hot state that should stay active in the assistant's notepad.
- Use episodic_memory_record / episodic_memory_invalidate (when available) to distill concise, self-contained long-term facts, preferences, decisions, or lessons learned.
- Prefer reusing existing tags from the provided tag vocabulary rather than inventing synonyms.
- If a newly established fact contradicts or replaces an existing episodic memory shown in the candidate list, pass supersedes_id to replace it cleanly.
- If nothing durable changed, make NO tool calls and conclude briefly.`

// MemoryCurator inspects completed turns asynchronously, triggers deterministic L3 timeline archival,
// and coordinates updates to L1 sectioned working memory and L2 episodic memory.
type MemoryCurator struct {
	llm           LLMClient
	chat          ChatService
	working       WorkingMemoryService
	episodic      EpisodicMemoryService
	archive       ArchiveMemoryService
	tools         []Tool
	model         string
	effort        domain.ReasoningEffort
	modelResolver func(ctx context.Context) (string, domain.ReasoningEffort)
}

// NewMemoryCurator constructs the asynchronous Memory Curator Agent.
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

// WithPhase2Memory enables unified L2 episodic curation + deterministic L3 timeline archival.
func (c *MemoryCurator) WithPhase2Memory(ep EpisodicMemoryService, ar ArchiveMemoryService, extraTools ...Tool) *MemoryCurator {
	c.episodic = ep
	c.archive = ar
	c.tools = append(c.tools, extraTools...)
	return c
}

// WithModelResolver dynamically resolves curator model & effort from live Admin settings.
func (c *MemoryCurator) WithModelResolver(fn func(ctx context.Context) (string, domain.ReasoningEffort)) *MemoryCurator {
	c.modelResolver = fn
	return c
}

// CurateAfterRun runs deterministic timeline archival plus one lightweight LLM curation pass
// after a main Agent Loop turn completes.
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

	// 1. Deterministic post-turn L3 timeline archival (zero LLM cost, watermark-idempotent).
	if c.archive != nil {
		_, _ = c.archive.ArchiveTimelineRange(ctx, userID, assistantID, asst.LastSeq, 4)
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

	// 2. Phase 2 L2 episodic context: inject Top-30 existing tags for convergence + Top-5 similar memories.
	if c.episodic != nil {
		if topTags, err := c.episodic.ListTopTags(ctx, userID, assistantID, 30); err == nil && len(topTags) > 0 {
			sb.WriteString("\n=== Existing Episodic Tags (Prefer Reusing) ===\n")
			parts := make([]string, 0, len(topTags))
			for _, tc := range topTags {
				parts = append(parts, fmt.Sprintf("%s(%d)", tc.Tag, tc.Count))
			}
			sb.WriteString(strings.Join(parts, ", "))
			sb.WriteString("\n")
		}

		var recentSummary strings.Builder
		for _, m := range recentMsgs {
			if strings.TrimSpace(m.ContentText) != "" {
				recentSummary.WriteString(m.ContentText)
				recentSummary.WriteByte('\n')
			}
		}
		if q := strings.TrimSpace(truncate(recentSummary.String(), 600)); q != "" {
			if hits, err := c.episodic.Search(ctx, episodic.SearchInput{
				UserID:      userID,
				AssistantID: assistantID,
				Query:       q,
				TopK:        5,
			}); err == nil && len(hits) > 0 {
				sb.WriteString("\n=== Related Active Episodic Memories (Supersede if Outdated) ===\n")
				for _, h := range hits {
					sb.WriteString(fmt.Sprintf("- [id=%s tags=%s] %s\n",
						h.Memory.ID.String(), strings.Join(h.Memory.Tags, ","), h.Memory.Content))
				}
			}
		}
	}

	sb.WriteString("\n=== Recent Messages ===\n")
	for _, m := range recentMsgs {
		sb.WriteString(fmt.Sprintf("[seq=%d role=%s]: %s\n", m.Seq, m.Role, m.ContentText))
	}

	toolMap := make(map[string]Tool, len(c.tools))
	specs := make([]ToolSpec, 0, len(c.tools))
	for _, t := range c.tools {
		spec := t.Spec()
		if _, dup := toolMap[spec.Name]; !dup {
			toolMap[spec.Name] = t
			specs = append(specs, spec)
		}
	}

	model, effort := c.model, c.effort
	if c.modelResolver != nil {
		if m, e := c.modelResolver(ctx); m != "" || e != "" {
			if m != "" {
				model = m
			}
			if e != "" {
				effort = e
			}
		}
	}

	resp, err := c.llm.StreamResponse(ctx, LLMRequest{
		Model:        model,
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
		ReasoningEffort:   effort,
		PromptCacheKey:    fmt.Sprintf("u:%s:a:%s:curator", userID.String(), assistantID.String()),
		ParallelToolCalls: true,
	}, nil, nil)
	if err != nil {
		return fmt.Errorf("curator llm call: %w", err)
	}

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
