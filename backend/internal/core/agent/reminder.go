package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/pkg/id"
	"github.com/AspirinMX/yuki/pkg/tokens"
)

// ReminderBuildResult bundles newly ingested user messages + the rendered <system-reminder> for Step 2.
type ReminderBuildResult struct {
	UserMessageItems []ContextItem
	UserLLMItems     []LLMInputItem
	ReminderRecord   *SystemReminderRecord
	ReminderLLMItem  *LLMInputItem
	AddedTokens      int
	WorkingRevTo     int64
}

// BuildStepReminder executes Step 2 of the Codex-style 6-step Agent Loop:
//   - Loads any new user messages that arrived (initial turn or mid-loop steering)
//   - Injects current timestamp/timezone, due schedules, new user message notices,
//     working-memory rev deltas (NEVER full working memory), and 500-step budget warning
func (e *Engine) BuildStepReminder(
	ctx context.Context,
	assembled AssembledContext,
	runID uuid.UUID,
	stepNo int,
	inbox StepInbox,
	includeTime bool,
) (ReminderBuildResult, error) {
	now := e.nowFunc().UTC()
	tzName := "Asia/Shanghai"
	if e.userMeta != nil {
		if tz := strings.TrimSpace(e.userMeta.GetUserTimezone(ctx, assembled.Assistant.UserID)); tz != "" {
			tzName = tz
		}
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.UTC
		tzName = "UTC"
	}
	localNow := now.In(loc)

	var res ReminderBuildResult
	res.WorkingRevTo = assembled.LastWorkingRev

	// 1. Fetch new user messages by seq so they enter context_items cleanly before the reminder.
	var newUserMsgs []chat.Message
	if len(inbox.NewUserMsgSeqs) > 0 {
		minSeq, maxSeq := inbox.NewUserMsgSeqs[0], inbox.NewUserMsgSeqs[0]
		seqSet := make(map[int64]struct{}, len(inbox.NewUserMsgSeqs))
		for _, s := range inbox.NewUserMsgSeqs {
			seqSet[s] = struct{}{}
			if s < minSeq {
				minSeq = s
			}
			if s > maxSeq {
				maxSeq = s
			}
		}
		fetched, err := e.chat.ListMessagesRange(ctx, assembled.Assistant.UserID, assembled.Assistant.ID, minSeq, maxSeq, len(inbox.NewUserMsgSeqs)+10)
		if err != nil {
			return ReminderBuildResult{}, fmt.Errorf("load inbox user messages: %w", err)
		}
		for _, m := range fetched {
			if _, ok := seqSet[m.Seq]; ok && m.Role == chat.RoleUser {
				newUserMsgs = append(newUserMsgs, m)
			}
		}
	}

	for _, m := range newUserMsgs {
		storedItem, hydratedItem, tokCount, err := e.buildUserMessageItems(ctx, assembled.Assistant.UserID, assembled.Assistant.ID, runID, assembled.Epoch, stepNo, m)
		if err != nil {
			return ReminderBuildResult{}, err
		}
		res.UserMessageItems = append(res.UserMessageItems, storedItem)
		res.UserLLMItems = append(res.UserLLMItems, hydratedItem)
		res.AddedTokens += tokCount
	}

	// 2. Assemble <system-reminder> sections.
	var triggerKinds []string
	var sections []string
	var scheduleIDs []uuid.UUID
	var userMsgSeqs []int64
	var workingRevFrom, workingRevTo *int64

	if includeTime || stepNo == 1 || len(inbox.DueSchedules) > 0 || len(newUserMsgs) > 0 {
		triggerKinds = append(triggerKinds, "time")
		sections = append(sections, fmt.Sprintf("[Current Time]\n%s (%s)", localNow.Format(time.RFC3339), tzName))
	}

	// Mid-loop newly arrived user messages notice (stepNo > 1 means arrived while agent was busy!).
	if stepNo > 1 && len(newUserMsgs) > 0 {
		triggerKinds = append(triggerKinds, "new_user_msg")
		var sb strings.Builder
		sb.WriteString("[New User Messages Arrived During Execution]\n")
		for _, m := range newUserMsgs {
			userMsgSeqs = append(userMsgSeqs, m.Seq)
			sb.WriteString(fmt.Sprintf("- seq=%d: %s\n", m.Seq, m.ContentText))
		}
		sections = append(sections, strings.TrimSpace(sb.String()))
	} else {
		for _, m := range newUserMsgs {
			userMsgSeqs = append(userMsgSeqs, m.Seq)
		}
	}

	// Due schedules & proactive friend wakeups (fired while idle OR mid-loop!).
	if len(inbox.DueSchedules) > 0 {
		var explicitScheds []DueScheduleEvent
		var proactiveChats []DueScheduleEvent
		var proactiveNews []DueScheduleEvent
		for _, ds := range inbox.DueSchedules {
			switch ds.Kind {
			case ScheduleKindProactiveChat:
				proactiveChats = append(proactiveChats, ds)
			case ScheduleKindProactiveNews:
				proactiveNews = append(proactiveNews, ds)
			default:
				explicitScheds = append(explicitScheds, ds)
			}
		}

		if len(explicitScheds) > 0 {
			triggerKinds = append(triggerKinds, "schedule")
			var sb strings.Builder
			sb.WriteString("[Scheduled Tasks Due]\n")
			for _, ds := range explicitScheds {
				if ds.ScheduleID != uuid.Nil {
					scheduleIDs = append(scheduleIDs, ds.ScheduleID)
				}
				sb.WriteString(fmt.Sprintf("- [%s] (%s, triggered=%s): %s\n",
					ds.Name, ds.ScheduleID.String(), ds.TriggeredAt.In(loc).Format(time.RFC3339), ds.PromptPayload))
			}
			sections = append(sections, strings.TrimSpace(sb.String()))
		}

		// Spontaneous friend check-in: intentionally minimal (NO redundant memory dump — L0 already remembers).
		if len(proactiveChats) > 0 {
			triggerKinds = append(triggerKinds, ScheduleKindProactiveChat)
			sections = append(sections, "[Spontaneous Friend Check-in]\n"+
				"This is a casual random moment to drop the user a message like a WeChat friend if it feels natural based on your conversation history. "+
				"Send 1-2 short, relaxed bubbles via send_message, or stay completely silent if nothing feels natural right now.")
		}

		// Interest-based NewsNow share: provide pre-fetched deduplicated headlines, zero Tavily calls.
		if len(proactiveNews) > 0 {
			triggerKinds = append(triggerKinds, ScheduleKindProactiveNews)
			var sb strings.Builder
			sb.WriteString("[Interesting News to Share]\n")
			sb.WriteString("Below are fresh trending items matching the user's chosen interests (already fetched from our shared NewsNow feed — do NOT call web_search). ")
			sb.WriteString("Pick at most ONE item you think they'd genuinely enjoy, share it casually like a WeChat friend in 1-2 short bubbles via send_message (passing the link in web_sources), or finish silently if nothing looks interesting.\n")
			for _, ds := range proactiveNews {
				if strings.TrimSpace(ds.PromptPayload) != "" {
					sb.WriteString(strings.TrimSpace(ds.PromptPayload))
					sb.WriteString("\n")
				}
			}
			sections = append(sections, strings.TrimSpace(sb.String()))
		}
	}

	// Working memory DELTA broadcast ONLY (Invariant #9 — never dump full working memory).
	if e.working != nil {
		prevStep := stepNo - 1
		deltas, latestRev, err := e.working.ListUnseenDeltas(ctx, assembled.Assistant.UserID, assembled.Assistant.ID, assembled.LastWorkingRev, &runID, prevStep)
		if err != nil {
			return ReminderBuildResult{}, fmt.Errorf("list unseen working memory deltas: %w", err)
		}
		if latestRev > res.WorkingRevTo {
			res.WorkingRevTo = latestRev
		}
		if len(deltas) > 0 {
			triggerKinds = append(triggerKinds, "working_memory_delta")
			fromRev := assembled.LastWorkingRev + 1
			toRev := latestRev
			workingRevFrom = &fromRev
			workingRevTo = &toRev
			renderedDelta := e.working.RenderDeltaReminder(deltas, fromRev, toRev)
			if renderedDelta != "" {
				sections = append(sections, renderedDelta)
			}
		}
	}

	// Platform Invariant #8: No hard per-turn step cap, but warn after soft_step_warn (500).
	softWarn := assembled.Assistant.ModelConfig.SoftStepWarn
	hardGrace := assembled.Assistant.ModelConfig.HardStepGrace
	if softWarn > 0 && stepNo >= softWarn {
		triggerKinds = append(triggerKinds, "step_warning")
		remaining := (softWarn + hardGrace) - stepNo
		if remaining < 0 {
			remaining = 0
		}
		sections = append(sections, fmt.Sprintf(
			"[Step Budget Warning]\nYou have executed %d consecutive loop steps without finishing. "+
				"Pause and evaluate whether you are stuck or repeating work: switch strategy immediately, "+
				"or honestly tell the user via send_message what is blocking you and finish. "+
				"Execution will automatically stop in %d steps if still running.",
			stepNo, remaining,
		))
	}

	if len(sections) == 0 {
		return res, nil
	}

	rendered := fmt.Sprintf("<system-reminder step=\"%d\" kinds=\"%s\">\n%s\n</system-reminder>",
		stepNo, strings.Join(triggerKinds, ","), strings.Join(sections, "\n\n"))

	remID := id.New()
	rID := runID
	rec := &SystemReminderRecord{
		ID:              remID,
		UserID:          assembled.Assistant.UserID,
		AssistantID:     assembled.Assistant.ID,
		RunID:           &rID,
		Epoch:           assembled.Epoch,
		StepNo:          stepNo,
		TriggerKinds:    triggerKinds,
		WorkingRevFrom:  workingRevFrom,
		WorkingRevTo:    workingRevTo,
		ScheduleIDs:     scheduleIDs,
		UserMsgSeqs:     userMsgSeqs,
		RenderedContent: rendered,
		CreatedAt:       now,
	}
	llmItem := &LLMInputItem{
		Type: "message",
		Role: "user",
		Content: []ContentPart{
			{Type: "input_text", Text: rendered},
		},
	}
	res.ReminderRecord = rec
	res.ReminderLLMItem = llmItem
	res.AddedTokens += tokens.EstimateText(rendered)
	return res, nil
}

func (e *Engine) buildUserMessageItems(
	ctx context.Context,
	userID, assistantID, runID uuid.UUID,
	epoch, stepNo int,
	msg chat.Message,
) (ContextItem, LLMInputItem, int, error) {
	storedParts := make([]ContentPart, 0, len(msg.Parts)+1)
	hasText := false
	for _, p := range msg.Parts {
		switch p.Type {
		case "text":
			if strings.TrimSpace(p.Text) != "" {
				hasText = true
				storedParts = append(storedParts, ContentPart{Type: "input_text", Text: p.Text})
			}
		case "image":
			if p.AssetID != nil {
				storedParts = append(storedParts, ContentPart{
					Type:     "input_image",
					AssetID:  p.AssetID,
					MimeType: p.MimeType,
					Filename: p.Filename,
					Detail:   "auto",
				})
			}
		case "file", "audio":
			if p.AssetID != nil {
				storedParts = append(storedParts, ContentPart{
					Type:     "input_file",
					AssetID:  p.AssetID,
					MimeType: p.MimeType,
					Filename: p.Filename,
				})
			}
		}
	}
	if !hasText && strings.TrimSpace(msg.ContentText) != "" {
		storedParts = append([]ContentPart{{Type: "input_text", Text: msg.ContentText}}, storedParts...)
	}

	storedLLM := LLMInputItem{
		Type:    "message",
		Role:    "user",
		Content: storedParts,
	}
	payloadBytes, err := mustMarshalJSON(storedLLM)
	if err != nil {
		return ContextItem{}, LLMInputItem{}, 0, err
	}

	hydratedParts, extraToks, err := e.hydrateContentParts(ctx, userID, storedParts)
	if err != nil {
		return ContextItem{}, LLMInputItem{}, 0, err
	}
	hydratedLLM := LLMInputItem{
		Type:    "message",
		Role:    "user",
		Content: hydratedParts,
	}

	tokCount := tokens.EstimateText(msg.ContentText) + extraToks + 8
	mID := msg.ID
	rID := runID
	ci := ContextItem{
		UserID:       userID,
		AssistantID:  assistantID,
		RunID:        &rID,
		Epoch:        epoch,
		StepNo:       stepNo,
		ItemType:     "user_message",
		RefMessageID: &mID,
		Payload:      payloadBytes,
		TokenCount:   tokCount,
		CreatedAt:    e.nowFunc().UTC(),
	}
	return ci, hydratedLLM, tokCount, nil
}
