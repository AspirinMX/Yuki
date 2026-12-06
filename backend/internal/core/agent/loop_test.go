package agent_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/agent/tools"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/media"
	"github.com/AspirinMX/yuki/pkg/id"
)

type memAgentStore struct {
	mu          sync.Mutex
	runs        map[uuid.UUID]agent.Run
	reminders   []agent.SystemReminderRecord
	toolCalls   []agent.ToolCallRecord
	items       []agent.ContextItem
	checkpoints map[int]agent.ContextCheckpoint
	nextItemID  int64
	asstEpoch   *int
}

func newMemAgentStore(epochPtr *int) *memAgentStore {
	return &memAgentStore{
		runs:        make(map[uuid.UUID]agent.Run),
		checkpoints: make(map[int]agent.ContextCheckpoint),
		asstEpoch:   epochPtr,
	}
}

func (s *memAgentStore) CreateRun(ctx context.Context, run agent.Run) (agent.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs[run.ID] = run
	return run, nil
}
func (s *memAgentStore) GetRun(ctx context.Context, userID, runID uuid.UUID) (agent.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.runs[runID]
	if !ok || r.UserID != userID {
		return agent.Run{}, domain.ErrNotFound
	}
	return r, nil
}
func (s *memAgentStore) AdminGetRun(ctx context.Context, runID uuid.UUID) (agent.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs[runID], nil
}
func (s *memAgentStore) ListRuns(ctx context.Context, userID, assistantID uuid.UUID, limit, offset int) ([]agent.Run, error) {
	return nil, nil
}
func (s *memAgentStore) AdminListRuns(ctx context.Context, status string, minSteps, limit, offset int) ([]agent.Run, error) {
	return nil, nil
}
func (s *memAgentStore) FinishRun(ctx context.Context, runID uuid.UUID, status string, errInfo json.RawMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.runs[runID]
	r.Status = status
	r.ErrorInfo = errInfo
	s.runs[runID] = r
	return nil
}
func (s *memAgentStore) GetRunTrace(ctx context.Context, userID, runID uuid.UUID) (agent.RunTrace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return agent.RunTrace{Run: s.runs[runID], Reminders: s.reminders, ToolCalls: s.toolCalls}, nil
}
func (s *memAgentStore) AdminGetRunTrace(ctx context.Context, runID uuid.UUID) (agent.RunTrace, error) {
	return s.GetRunTrace(ctx, uuid.Nil, runID)
}
func (s *memAgentStore) AdminListToolCalls(ctx context.Context, reviewDecision string, limit, offset int) ([]agent.ToolCallRecord, error) {
	return s.toolCalls, nil
}
func (s *memAgentStore) GetAdminOverview(ctx context.Context) (agent.AdminOverview, error) {
	return agent.AdminOverview{}, nil
}
func (s *memAgentStore) GetLatestCheckpoint(ctx context.Context, userID, assistantID uuid.UUID, epoch int) (*agent.ContextCheckpoint, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp, ok := s.checkpoints[epoch]
	if !ok {
		return nil, nil
	}
	return &cp, nil
}
func (s *memAgentStore) ListContextItems(ctx context.Context, userID, assistantID uuid.UUID, epoch int) ([]agent.ContextItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []agent.ContextItem
	for _, it := range s.items {
		if it.Epoch == epoch {
			out = append(out, it)
		}
	}
	return out, nil
}
func (s *memAgentStore) GetLastInjectedWorkingRev(ctx context.Context, userID, assistantID uuid.UUID, epoch int) (int64, error) {
	return 0, nil
}
func (s *memAgentStore) GetLatestRunUsage(ctx context.Context, userID, assistantID uuid.UUID) (int, int, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.runs {
		return r.LastInputTokens, r.LastCachedTokens, r.LastOutputTokens, nil
	}
	return 0, 0, 0, nil
}
func (s *memAgentStore) PersistStep(ctx context.Context, batch agent.PersistStepBatch) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if batch.Reminder != nil {
		s.reminders = append(s.reminders, *batch.Reminder)
	}
	s.toolCalls = append(s.toolCalls, batch.ToolCalls...)
	for _, it := range batch.ContextItems {
		s.nextItemID++
		it.ID = s.nextItemID
		s.items = append(s.items, it)
	}
	r := s.runs[batch.RunID]
	r.TotalSteps = batch.StepNo
	if r.SoftWarnedAt == nil && batch.SoftWarnedAt != nil {
		r.SoftWarnedAt = batch.SoftWarnedAt
	}
	r.LastInputTokens = batch.Usage.InputTokens
	r.LastCachedTokens = batch.Usage.CachedTokens
	r.LastOutputTokens = batch.Usage.OutputTokens
	s.runs[batch.RunID] = r
	return nil
}
func (s *memAgentStore) SaveCompactCheckpoint(ctx context.Context, cp agent.ContextCheckpoint, retained []agent.ContextItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.checkpoints[cp.Epoch] = cp
	for _, it := range retained {
		s.nextItemID++
		it.ID = s.nextItemID
		s.items = append(s.items, it)
	}
	if s.asstEpoch != nil {
		*s.asstEpoch = cp.Epoch
	}
	return nil
}

type memChatStub struct {
	mu       sync.Mutex
	asst     chat.Assistant
	messages []chat.Message
}

func (c *memChatStub) GetAssistant(ctx context.Context, userID, assistantID uuid.UUID) (chat.Assistant, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.asst, nil
}
func (c *memChatStub) CreateAssistantMessage(ctx context.Context, userID, assistantID uuid.UUID, runID, toolCallID *uuid.UUID, content string, parts []chat.MessagePart, replyToSeq *int64) (chat.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asst.LastSeq++
	msg := chat.Message{
		ID:          id.New(),
		UserID:      userID,
		AssistantID: assistantID,
		Seq:         c.asst.LastSeq,
		Role:        chat.RoleAssistant,
		SenderType:  chat.SenderSendMessage,
		RunID:       runID,
		ToolCallID:  toolCallID,
		ContentText: content,
		Parts:       parts,
	}
	c.messages = append(c.messages, msg)
	return msg, nil
}
func (c *memChatStub) CreateSystemMessage(ctx context.Context, userID, assistantID uuid.UUID, content string, parts []chat.MessagePart) (chat.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asst.LastSeq++
	msg := chat.Message{
		ID:          id.New(),
		UserID:      userID,
		AssistantID: assistantID,
		Seq:         c.asst.LastSeq,
		Role:        chat.RoleSystemEvent,
		SenderType:  chat.SenderSystem,
		ContentText: content,
	}
	c.messages = append(c.messages, msg)
	return msg, nil
}
func (c *memChatStub) ListMessagesRange(ctx context.Context, userID, assistantID uuid.UUID, fromSeq, toSeq int64, limit int) ([]chat.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []chat.Message
	for _, m := range c.messages {
		if m.Seq >= fromSeq && m.Seq <= toSeq {
			out = append(out, m)
		}
	}
	return out, nil
}

func (c *memChatStub) ListPendingUserMessages(_ context.Context, userID, assistantID uuid.UUID, seqs []int64) ([]chat.Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []chat.Message
	for _, m := range c.messages {
		if m.UserID == userID && m.AssistantID == assistantID && m.Role == chat.RoleUser && slices.Contains(seqs, m.Seq) {
			out = append(out, m)
		}
	}
	return out, nil
}
func (c *memChatStub) CreateSchedule(ctx context.Context, userID, assistantID uuid.UUID, in chat.CreateScheduleInput) (chat.AssistantSchedule, error) {
	return chat.AssistantSchedule{}, nil
}
func (c *memChatStub) ListSchedules(ctx context.Context, userID, assistantID uuid.UUID) ([]chat.AssistantSchedule, error) {
	return nil, nil
}
func (c *memChatStub) DeleteSchedule(ctx context.Context, userID, scheduleID uuid.UUID) error {
	return nil
}
func (c *memChatStub) MarkScheduleTriggered(ctx context.Context, scheduleID uuid.UUID) error {
	return nil
}

type scriptedLLM struct {
	mu       sync.Mutex
	requests []agent.LLMRequest
	handler  func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error)
}

func (l *scriptedLLM) StreamResponse(ctx context.Context, req agent.LLMRequest, onItemDone func(agent.LLMInputItem), onHeartbeat func()) (agent.LLMResponse, error) {
	l.mu.Lock()
	idx := len(l.requests)
	l.requests = append(l.requests, req)
	l.mu.Unlock()
	return l.handler(idx, req, onItemDone)
}

func TestCodexSixStepLoopEncryptedReasoningAcrossModelSwitchAndPersistence(t *testing.T) {
	ctx := context.Background()
	userID := id.New()
	asstID := id.New()

	chatStub := &memChatStub{
		asst: chat.Assistant{
			ID:           asstID,
			UserID:       userID,
			Name:         "Yuki",
			SystemPrompt: "Helpful assistant",
			ModelName:    domain.DefaultModelName,
			ModelConfig:  chat.DefaultModelConfig(),
			CurrentEpoch: 1,
			LastSeq:      1,
		},
		messages: []chat.Message{
			{ID: id.New(), UserID: userID, AssistantID: asstID, Seq: 1, Role: chat.RoleUser, ContentText: "Hi Yuki"},
		},
	}
	store := newMemAgentStore(&chatStub.asst.CurrentEpoch)

	llm := &scriptedLLM{
		handler: func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			if callIdx == 0 {
				// Step 1: emit encrypted reasoning + non-streaming atomic send_message tool call.
				rItem := agent.LLMInputItem{
					Type:             "reasoning",
					ID:               "rs_step1",
					EncryptedContent: "ENCRYPTED_CHAIN_STEP1",
				}
				fcItem := agent.LLMInputItem{
					Type:      "function_call",
					CallID:    "call_msg_1",
					Name:      "send_message",
					Arguments: `{"content":"你好！我在呢"}`,
				}
				if onItemDone != nil {
					onItemDone(rItem)
					onItemDone(fcItem)
				}
				// Simulate assistant switching model between Step 1 and Step 2!
				chatStub.mu.Lock()
				chatStub.asst.ModelName = "gpt-6.2-mini"
				chatStub.mu.Unlock()
				return agent.LLMResponse{
					ID:          "resp_1",
					OutputItems: []agent.LLMInputItem{rItem, fcItem},
					Usage:       agent.LLMUsage{InputTokens: 200, CachedTokens: 0, OutputTokens: 30},
				}, nil
			}
			// Step 2: model stops calling tools and outputs internal-only text (must NOT become a user message).
			internalMsg := agent.LLMInputItem{
				Type:    "message",
				Role:    "assistant",
				Content: []agent.ContentPart{{Type: "output_text", Text: "internal completion note"}},
			}
			return agent.LLMResponse{
				ID:          "resp_2",
				OutputItems: []agent.LLMInputItem{internalMsg},
				Usage:       agent.LLMUsage{InputTokens: 300, CachedTokens: 180, OutputTokens: 10},
			}, nil
		},
	}

	engine := agent.NewEngine(agent.EngineDeps{
		Store: store,
		LLM:   llm,
		Chat:  chatStub,
		Tools: []agent.Tool{tools.NewSendMessageTool(chatStub, nil, nil, nil, nil)},
	})

	run, err := engine.RunLoopToIdle(ctx, userID, asstID, "wf-1", "user_message", agent.StepInbox{
		NewUserMsgSeqs: []int64{1},
	}, nil)
	require.NoError(t, err)
	require.Equal(t, "completed", run.Status)
	require.Equal(t, 2, run.TotalSteps)

	// Verify ONLY send_message reached user chat messages (internal assistant output_text did NOT!).
	require.Len(t, chatStub.messages, 2)
	require.Equal(t, "你好！我在呢", chatStub.messages[1].ContentText)
	require.Equal(t, chat.SenderSendMessage, chatStub.messages[1].SenderType)

	// Verify first-class persistence of system_reminders AND tool_calls (Invariant #7).
	require.NotEmpty(t, store.reminders)
	require.Len(t, store.toolCalls, 1)
	require.Equal(t, "send_message", store.toolCalls[0].ToolName)
	require.NotNil(t, store.toolCalls[0].SentMessageID)

	// Verify Platform Invariant #5: encrypted_content from Step 1 was replayed verbatim on Step 2 even after model switch!
	require.Len(t, llm.requests, 2)
	require.Equal(t, "gpt-6.2-mini", llm.requests[1].Model)
	foundEncrypted := false
	for _, it := range llm.requests[1].Input {
		if it.Type == "reasoning" && it.EncryptedContent == "ENCRYPTED_CHAIN_STEP1" {
			foundEncrypted = true
		}
	}
	require.True(t, foundEncrypted, "reasoning.encrypted_content must be replayed verbatim after model switch")
}

func TestSelfSentCompactAt80PercentThreshold(t *testing.T) {
	ctx := context.Background()
	userID := id.New()
	asstID := id.New()

	cfg := chat.DefaultModelConfig()
	cfg.MaxInputTokens = 1000 // 80% threshold = 800 tokens for test
	cfg.CompactRatio = 0.80

	chatStub := &memChatStub{
		asst: chat.Assistant{
			ID:           asstID,
			UserID:       userID,
			Name:         "Yuki",
			SystemPrompt: "Helper",
			ModelName:    domain.DefaultModelName,
			ModelConfig:  cfg,
			CurrentEpoch: 1,
			LastSeq:      1,
		},
		messages: []chat.Message{
			{ID: id.New(), UserID: userID, AssistantID: asstID, Seq: 1, Role: chat.RoleUser, ContentText: strings.Repeat("long context text ", 400)},
		},
	}
	store := newMemAgentStore(&chatStub.asst.CurrentEpoch)

	compactCalled := false
	llm := &scriptedLLM{
		handler: func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			if strings.Contains(req.Instructions, "context compactor") {
				compactCalled = true
				return agent.LLMResponse{
					ID: "resp_compact",
					OutputItems: []agent.LLMInputItem{
						{Type: "message", Role: "assistant", Content: []agent.ContentPart{{Type: "output_text", Text: "Compacted summary of earlier history."}}},
					},
				}, nil
			}
			return agent.LLMResponse{
				ID:          "resp_main",
				OutputItems: []agent.LLMInputItem{{Type: "message", Role: "assistant", Content: []agent.ContentPart{{Type: "output_text", Text: "done"}}}},
			}, nil
		},
	}

	engine := agent.NewEngine(agent.EngineDeps{
		Store: store,
		LLM:   llm,
		Chat:  chatStub,
	})

	run, err := engine.RunLoopToIdle(ctx, userID, asstID, "wf-compact", "user_message", agent.StepInbox{
		NewUserMsgSeqs: []int64{1},
	}, nil)
	require.NoError(t, err)
	require.Equal(t, "completed", run.Status)
	require.True(t, compactCalled, "must trigger self-sent Responses API compact when >= 80% max input")
	require.Equal(t, 2, chatStub.asst.CurrentEpoch)
	require.Contains(t, store.checkpoints[2].SummaryText, "Compacted summary")
}

func TestStepSoftWarningAndHardStopGrace(t *testing.T) {
	ctx := context.Background()
	userID := id.New()
	asstID := id.New()

	cfg := chat.DefaultModelConfig()
	cfg.SoftStepWarn = 3
	cfg.HardStepGrace = 2 // Hard stop triggers at step 6 (after steps 3,4,5 warned)

	chatStub := &memChatStub{
		asst: chat.Assistant{
			ID:           asstID,
			UserID:       userID,
			Name:         "Yuki",
			SystemPrompt: "Helper",
			ModelName:    domain.DefaultModelName,
			ModelConfig:  cfg,
			CurrentEpoch: 1,
			LastSeq:      1,
		},
		messages: []chat.Message{
			{ID: id.New(), UserID: userID, AssistantID: asstID, Seq: 1, Role: chat.RoleUser, ContentText: "loop forever"},
		},
	}
	store := newMemAgentStore(&chatStub.asst.CurrentEpoch)

	llm := &scriptedLLM{
		handler: func(callIdx int, req agent.LLMRequest, onItemDone func(agent.LLMInputItem)) (agent.LLMResponse, error) {
			fc := agent.LLMInputItem{
				Type:      "function_call",
				CallID:    "call_loop",
				Name:      "send_message",
				Arguments: `{"content":"still trying"}`,
			}
			if onItemDone != nil {
				onItemDone(fc)
			}
			return agent.LLMResponse{ID: "resp", OutputItems: []agent.LLMInputItem{fc}}, nil
		},
	}

	engine := agent.NewEngine(agent.EngineDeps{
		Store: store,
		LLM:   llm,
		Chat:  chatStub,
		Tools: []agent.Tool{tools.NewSendMessageTool(chatStub, nil, nil, nil, nil)},
	})

	run, err := engine.RunLoopToIdle(ctx, userID, asstID, "wf-loop", "user_message", agent.StepInbox{
		NewUserMsgSeqs: []int64{1},
	}, nil)
	require.NoError(t, err)
	require.Equal(t, "force_stopped", run.Status)
	require.NotNil(t, run.SoftWarnedAt)
	require.Equal(t, 3, *run.SoftWarnedAt)

	warnedCount := 0
	for _, rem := range store.reminders {
		if strings.Contains(rem.RenderedContent, "Step Budget Warning") {
			warnedCount++
		}
	}
	require.Equal(t, 3, warnedCount) // steps 3, 4, 5 received soft warning before step 6 hard-stopped!
	lastMsg := chatStub.messages[len(chatStub.messages)-1]
	require.Equal(t, chat.RoleSystemEvent, lastMsg.Role)
}

type messageAssetReader map[uuid.UUID]media.Asset

func (r messageAssetReader) GetAsset(_ context.Context, userID, assetID uuid.UUID) (media.Asset, error) {
	asset, ok := r[assetID]
	if !ok || asset.UserID != userID {
		return media.Asset{}, domain.ErrNotFound
	}
	return asset, nil
}

func TestSendMessageAttachesOwnedUploadedImagesInline(t *testing.T) {
	userID, assistantID := id.New(), id.New()
	img, pdf, pending, foreign := id.New(), id.New(), id.New(), id.New()
	assets := messageAssetReader{
		img:     {UserID: userID, MimeType: "image/png", Filename: "screenshot.png", UploadStatus: media.UploadStatusUploaded},
		pdf:     {UserID: userID, MimeType: "application/pdf", Filename: "report.pdf", UploadStatus: media.UploadStatusUploaded},
		pending: {UserID: userID, MimeType: "image/png", UploadStatus: media.UploadStatusPending},
		foreign: {UserID: id.New(), MimeType: "image/png", UploadStatus: media.UploadStatusUploaded},
	}
	chatStub := &memChatStub{}
	tool := tools.NewSendMessageTool(chatStub, nil, nil, nil, assets)
	execCtx := agent.ToolExecContext{UserID: userID, AssistantID: assistantID}
	send := func(ids ...uuid.UUID) agent.ToolResult {
		raw, err := json.Marshal(map[string]any{"content": "", "attachment_ids": ids})
		require.NoError(t, err)
		out, err := tool.Execute(context.Background(), execCtx, raw)
		require.NoError(t, err)
		return out
	}

	require.True(t, send(img, pending).IsError)
	require.True(t, send(foreign).IsError)
	require.False(t, send(img, pdf).IsError)
	messages, err := chatStub.ListMessagesRange(context.Background(), userID, assistantID, 1, 10, 10)
	require.NoError(t, err)
	require.Len(t, messages, 1)
	require.Len(t, messages[0].Parts, 2)
	require.Equal(t, "image", messages[0].Parts[0].Type)
	require.Equal(t, "screenshot.png", messages[0].Parts[0].Filename)
	require.Equal(t, "file", messages[0].Parts[1].Type)
}
