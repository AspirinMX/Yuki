package chat_test

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

type memChatRepo struct {
	mu         sync.Mutex
	assistants map[uuid.UUID]chat.Assistant
	messages   map[uuid.UUID][]chat.Message
	templates  map[uuid.UUID]chat.AssistantTemplate
	schedules  map[uuid.UUID]chat.AssistantSchedule
}

func newMemChatRepo() *memChatRepo {
	return &memChatRepo{
		assistants: make(map[uuid.UUID]chat.Assistant),
		messages:   make(map[uuid.UUID][]chat.Message),
		templates:  make(map[uuid.UUID]chat.AssistantTemplate),
		schedules:  make(map[uuid.UUID]chat.AssistantSchedule),
	}
}

func (m *memChatRepo) CreateAssistant(ctx context.Context, a chat.Assistant) (chat.Assistant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.assistants[a.ID] = a
	return a, nil
}

func (m *memChatRepo) GetAssistant(ctx context.Context, userID, assistantID uuid.UUID) (chat.Assistant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.assistants[assistantID]
	if !ok || a.UserID != userID {
		return chat.Assistant{}, domain.ErrNotFound
	}
	return a, nil
}

func (m *memChatRepo) ListAssistants(ctx context.Context, userID uuid.UUID, includeArchived bool) ([]chat.Assistant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []chat.Assistant
	for _, a := range m.assistants {
		if a.UserID == userID && (includeArchived || !a.Archived) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *memChatRepo) UpdateAssistant(ctx context.Context, a chat.Assistant) (chat.Assistant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.assistants[a.ID]
	if !ok || cur.UserID != a.UserID {
		return chat.Assistant{}, domain.ErrNotFound
	}
	m.assistants[a.ID] = a
	return a, nil
}

func (m *memChatRepo) DeleteAssistant(ctx context.Context, userID, assistantID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.assistants[assistantID]
	if !ok || cur.UserID != userID {
		return domain.ErrNotFound
	}
	delete(m.assistants, assistantID)
	return nil
}

func (m *memChatRepo) IncrementEpoch(ctx context.Context, userID, assistantID uuid.UUID) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.assistants[assistantID]
	if !ok || cur.UserID != userID {
		return 0, domain.ErrNotFound
	}
	cur.CurrentEpoch++
	m.assistants[assistantID] = cur
	return cur.CurrentEpoch, nil
}

func (m *memChatRepo) CreateTemplate(ctx context.Context, tpl chat.AssistantTemplate) (chat.AssistantTemplate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.templates[tpl.ID] = tpl
	return tpl, nil
}

func (m *memChatRepo) GetTemplate(ctx context.Context, tplID uuid.UUID) (chat.AssistantTemplate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.templates[tplID]
	if !ok {
		return chat.AssistantTemplate{}, domain.ErrNotFound
	}
	return t, nil
}

func (m *memChatRepo) ListTemplates(ctx context.Context) ([]chat.AssistantTemplate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []chat.AssistantTemplate
	for _, t := range m.templates {
		out = append(out, t)
	}
	return out, nil
}

func (m *memChatRepo) UpdateTemplate(ctx context.Context, tpl chat.AssistantTemplate) (chat.AssistantTemplate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.templates[tpl.ID] = tpl
	return tpl, nil
}

func (m *memChatRepo) DeleteTemplate(ctx context.Context, tplID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.templates, tplID)
	return nil
}

func (m *memChatRepo) AppendMessage(ctx context.Context, msg chat.Message) (chat.Message, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.assistants[msg.AssistantID]
	if !ok || a.UserID != msg.UserID {
		return chat.Message{}, false, domain.ErrNotFound
	}
	if msg.ClientMsgID != nil {
		for _, existing := range m.messages[msg.AssistantID] {
			if existing.ClientMsgID != nil && *existing.ClientMsgID == *msg.ClientMsgID {
				return existing, true, nil
			}
		}
	}
	a.LastSeq++
	msg.Seq = a.LastSeq
	a.LastMessageAt = &msg.CreatedAt
	m.assistants[msg.AssistantID] = a
	m.messages[msg.AssistantID] = append(m.messages[msg.AssistantID], msg)
	return msg, false, nil
}

func (m *memChatRepo) ListMessages(ctx context.Context, userID, assistantID uuid.UUID, beforeSeq, afterSeq *int64, limit int) ([]chat.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []chat.Message
	for _, msg := range m.messages[assistantID] {
		if msg.UserID != userID {
			continue
		}
		if beforeSeq != nil && msg.Seq >= *beforeSeq {
			continue
		}
		if afterSeq != nil && msg.Seq <= *afterSeq {
			continue
		}
		out = append(out, msg)
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (m *memChatRepo) ListMessagesRange(ctx context.Context, userID, assistantID uuid.UUID, fromSeq, toSeq int64, limit int) ([]chat.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []chat.Message
	for _, msg := range m.messages[assistantID] {
		if msg.UserID == userID && msg.Seq >= fromSeq && msg.Seq <= toSeq {
			out = append(out, msg)
		}
	}
	return out, nil
}

func (m *memChatRepo) GetLatestMessagesByAssistants(ctx context.Context, userID uuid.UUID, assistantIDs []uuid.UUID) (map[uuid.UUID]chat.Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[uuid.UUID]chat.Message)
	for _, aid := range assistantIDs {
		msgs := m.messages[aid]
		if len(msgs) > 0 && msgs[len(msgs)-1].UserID == userID {
			out[aid] = msgs[len(msgs)-1]
		}
	}
	return out, nil
}

func (m *memChatRepo) MarkRead(ctx context.Context, userID, assistantID uuid.UUID, lastReadSeq int64) (int64, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.assistants[assistantID]
	if !ok || a.UserID != userID {
		return 0, 0, domain.ErrNotFound
	}
	if lastReadSeq > a.LastReadSeq {
		a.LastReadSeq = lastReadSeq
	}
	if a.LastReadSeq > a.LastSeq {
		a.LastReadSeq = a.LastSeq
	}
	unread := max(0, a.LastSeq-a.LastReadSeq)
	a.UnreadCount = unread
	m.assistants[assistantID] = a
	return a.LastReadSeq, unread, nil
}

func (m *memChatRepo) CountUnread(ctx context.Context, userID, assistantID uuid.UUID) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.assistants[assistantID]
	var cnt int64
	for _, msg := range m.messages[assistantID] {
		if msg.Seq > a.LastReadSeq && msg.Role != chat.RoleUser {
			cnt++
		}
	}
	return cnt, nil
}

func (m *memChatRepo) CreateSchedule(ctx context.Context, sched chat.AssistantSchedule) (chat.AssistantSchedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.schedules[sched.ID] = sched
	return sched, nil
}

func (m *memChatRepo) WithActiveSchedule(ctx context.Context, userID, id uuid.UUID, fn func(chat.AssistantSchedule) error) error {
	schedule, err := m.GetSchedule(ctx, userID, id)
	if err != nil {
		return err
	}
	return fn(schedule)
}

func (m *memChatRepo) GetSchedule(ctx context.Context, userID, scheduleID uuid.UUID) (chat.AssistantSchedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.schedules[scheduleID]
	if !ok || s.UserID != userID {
		return chat.AssistantSchedule{}, domain.ErrNotFound
	}
	return s, nil
}

func (m *memChatRepo) ListSchedules(ctx context.Context, userID, assistantID uuid.UUID) ([]chat.AssistantSchedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []chat.AssistantSchedule
	for _, s := range m.schedules {
		if s.UserID == userID && s.AssistantID == assistantID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memChatRepo) ListUserSchedules(ctx context.Context, userID uuid.UUID) ([]chat.AssistantSchedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []chat.AssistantSchedule
	for _, s := range m.schedules {
		if s.UserID == userID {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memChatRepo) UpdateSchedule(ctx context.Context, sched chat.AssistantSchedule) (chat.AssistantSchedule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.schedules[sched.ID] = sched
	return sched, nil
}

func (m *memChatRepo) DeleteSchedule(ctx context.Context, userID, scheduleID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.schedules, scheduleID)
	return nil
}

func (m *memChatRepo) MarkScheduleTriggered(ctx context.Context, scheduleID uuid.UUID) error {
	return nil
}

type fakeDispatcher struct {
	signaled []int64
}

func (f *fakeDispatcher) SignalUserMessage(ctx context.Context, userID, assistantID uuid.UUID, msgSeq int64, coalesceMS int) error {
	f.signaled = append(f.signaled, msgSeq)
	return nil
}

func (f *fakeDispatcher) SignalCancel(ctx context.Context, userID, assistantID uuid.UUID, runID *uuid.UUID) error {
	return nil
}

func TestTimelineAtomicSeqIdempotencyAndMultiUserIsolation(t *testing.T) {
	ctx := context.Background()
	repo := newMemChatRepo()
	disp := &fakeDispatcher{}
	svc := chat.NewService(repo, nil, nil, disp, nil, nil)

	userA := id.New()
	userB := id.New()

	asst, err := svc.CreateAssistant(ctx, userA, chat.CreateAssistantInput{Name: "Coder"})
	require.NoError(t, err)
	require.Equal(t, domain.DefaultModelName, asst.ModelName)
	require.Equal(t, domain.AstraMaxInputTokens, asst.ModelConfig.MaxInputTokens)
	require.Equal(t, domain.AstraMaxOutputTokens, asst.ModelConfig.MaxOutputTokens)

	// Cross-user isolation: userB cannot see or message userA's assistant.
	_, err = svc.GetAssistant(ctx, userB, asst.ID)
	require.ErrorIs(t, err, domain.ErrNotFound)

	// Idempotent send via client_msg_id.
	cid := "client-1"
	m1, err := svc.SendUserMessage(ctx, userA, asst.ID, chat.SendUserMessageInput{
		ClientMsgID: &cid,
		ContentText: "hello",
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), m1.Seq)
	require.Equal(t, []int64{1}, disp.signaled)

	m1Dup, err := svc.SendUserMessage(ctx, userA, asst.ID, chat.SendUserMessageInput{
		ClientMsgID: &cid,
		ContentText: "hello",
	})
	require.NoError(t, err)
	require.Equal(t, m1.ID, m1Dup.ID)
	require.Equal(t, []int64{1}, disp.signaled) // did not re-signal duplicate

	// Assistant replies via send_message tool path -> seq=2, unread=1.
	m2, err := svc.CreateAssistantMessage(ctx, userA, asst.ID, nil, nil, "hi there!", nil, &m1.Seq)
	require.NoError(t, err)
	require.Equal(t, int64(2), m2.Seq)
	require.Equal(t, chat.SenderSendMessage, m2.SenderType)

	// SyncDelta returns only messages after cursor seq=1.
	deltas, err := svc.SyncDelta(ctx, userA, map[uuid.UUID]int64{asst.ID: 1}, 50)
	require.NoError(t, err)
	require.Len(t, deltas, 1)
	require.Len(t, deltas[0].Messages, 1)
	require.Equal(t, int64(2), deltas[0].Messages[0].Seq)
}

func TestListUserSchedulesAcrossAssistantsAndIsolation(t *testing.T) {
	ctx := context.Background()
	repo := newMemChatRepo()
	svc := chat.NewService(repo, nil, nil, nil, nil, nil)

	userA := id.New()
	userB := id.New()

	a1, err := svc.CreateAssistant(ctx, userA, chat.CreateAssistantInput{Name: "Morning"})
	require.NoError(t, err)
	a2, err := svc.CreateAssistant(ctx, userA, chat.CreateAssistantInput{Name: "Night"})
	require.NoError(t, err)
	b1, err := svc.CreateAssistant(ctx, userB, chat.CreateAssistantInput{Name: "Other"})
	require.NoError(t, err)

	_, err = svc.CreateSchedule(ctx, userA, a1.ID, chat.CreateScheduleInput{
		Name:          "早报",
		ScheduleType:  chat.ScheduleTypeCron,
		CronExpr:      "0 30 8 * * *",
		PromptPayload: "汇总早间新闻",
	})
	require.NoError(t, err)

	_, err = svc.CreateSchedule(ctx, userA, a2.ID, chat.CreateScheduleInput{
		Name:          "复盘",
		ScheduleType:  chat.ScheduleTypeCron,
		CronExpr:      "0 0 21 * * *",
		PromptPayload: "陪我复盘今天",
	})
	require.NoError(t, err)

	_, err = svc.CreateSchedule(ctx, userB, b1.ID, chat.CreateScheduleInput{
		Name:          "B 的任务",
		ScheduleType:  chat.ScheduleTypeCron,
		CronExpr:      "0 0 9 * * *",
		PromptPayload: "提醒 B",
	})
	require.NoError(t, err)

	allA, err := svc.ListUserSchedules(ctx, userA)
	require.NoError(t, err)
	require.Len(t, allA, 2)

	allB, err := svc.ListUserSchedules(ctx, userB)
	require.NoError(t, err)
	require.Len(t, allB, 1)
	require.Equal(t, b1.ID, allB[0].AssistantID)
}

func TestCreateAndUpdateIntervalSchedule(t *testing.T) {
	ctx := context.Background()
	repo := newMemChatRepo()
	svc := chat.NewService(repo, nil, nil, nil, nil, nil)

	userID := id.New()
	a, err := svc.CreateAssistant(ctx, userID, chat.CreateAssistantInput{Name: "Timer"})
	require.NoError(t, err)

	tooShort := 5
	_, err = svc.CreateSchedule(ctx, userID, a.ID, chat.CreateScheduleInput{
		Name:            "太短",
		ScheduleType:    chat.ScheduleTypeInterval,
		IntervalMinutes: &tooShort,
		PromptPayload:   "check",
	})
	require.Error(t, err)

	ten := 10
	created, err := svc.CreateSchedule(ctx, userID, a.ID, chat.CreateScheduleInput{
		Name:            "每十分钟",
		ScheduleType:    chat.ScheduleTypeInterval,
		IntervalMinutes: &ten,
		CronExpr:        "0 0 9 * * *",
		PromptPayload:   "check",
	})
	require.NoError(t, err)
	require.Equal(t, chat.ScheduleTypeInterval, created.ScheduleType)
	require.NotNil(t, created.IntervalMinutes)
	require.Equal(t, 10, *created.IntervalMinutes)
	require.Empty(t, created.CronExpr)
	require.Nil(t, created.RunAt)

	twenty := 20
	updated, err := svc.UpdateSchedule(ctx, userID, created.ID, chat.UpdateScheduleInput{
		IntervalMinutes: &twenty,
	})
	require.NoError(t, err)
	require.Equal(t, 20, *updated.IntervalMinutes)

	nine := 9
	_, err = svc.UpdateSchedule(ctx, userID, created.ID, chat.UpdateScheduleInput{
		IntervalMinutes: &nine,
	})
	require.Error(t, err)

	cron := "0 0 9 * * *"
	_, err = svc.UpdateSchedule(ctx, userID, created.ID, chat.UpdateScheduleInput{
		CronExpr: &cron,
	})
	require.Error(t, err)
}

func TestIntervalMinutesRejectedForCronSchedule(t *testing.T) {
	ctx := context.Background()
	repo := newMemChatRepo()
	svc := chat.NewService(repo, nil, nil, nil, nil, nil)

	userID := id.New()
	a, err := svc.CreateAssistant(ctx, userID, chat.CreateAssistantInput{Name: "Timer"})
	require.NoError(t, err)

	created, err := svc.CreateSchedule(ctx, userID, a.ID, chat.CreateScheduleInput{
		Name:          "每天",
		ScheduleType:  chat.ScheduleTypeCron,
		CronExpr:      "0 0 9 * * *",
		PromptPayload: "check",
	})
	require.NoError(t, err)

	ten := 10
	_, err = svc.UpdateSchedule(ctx, userID, created.ID, chat.UpdateScheduleInput{
		IntervalMinutes: &ten,
	})
	require.Error(t, err)
}
