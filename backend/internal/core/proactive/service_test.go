package proactive_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/proactive"
	"github.com/AspirinMX/yuki/pkg/id"
)

type stubDirectory struct {
	users      []proactive.UserCandidate
	assistants map[uuid.UUID][]proactive.AssistantCandidate
	messages   map[uuid.UUID][]proactive.RecentMessage
}

func (d *stubDirectory) ListActiveUsers(_ context.Context, limit, offset int) ([]proactive.UserCandidate, error) {
	if offset >= len(d.users) {
		return nil, nil
	}
	end := min(offset+limit, len(d.users))
	return d.users[offset:end], nil
}

func (d *stubDirectory) ListUserAssistants(_ context.Context, userID uuid.UUID) ([]proactive.AssistantCandidate, error) {
	return d.assistants[userID], nil
}

func (d *stubDirectory) ListRecentMessages(_ context.Context, _, assistantID uuid.UUID, limit int) ([]proactive.RecentMessage, error) {
	msgs := d.messages[assistantID]
	if len(msgs) > limit {
		return msgs[len(msgs)-limit:], nil
	}
	return msgs, nil
}

type stubNewsFetcher struct {
	bySource map[string][]proactive.NewsItem
}

func (n *stubNewsFetcher) FetchSource(_ context.Context, sourceID string) ([]proactive.NewsItem, error) {
	return n.bySource[sourceID], nil
}

type stubStateStore struct {
	daily map[string]int
	last  map[string]time.Time
	seen  map[string]map[string]bool
}

func newStubStateStore() *stubStateStore {
	return &stubStateStore{
		daily: make(map[string]int),
		last:  make(map[string]time.Time),
		seen:  make(map[string]map[string]bool),
	}
}

func (s *stubStateStore) GetDailyCount(_ context.Context, userID uuid.UUID, day string) (int, error) {
	return s.daily[userID.String()+":"+day], nil
}

func (s *stubStateStore) IncrDailyCount(_ context.Context, userID uuid.UUID, day string, _ time.Duration) error {
	s.daily[userID.String()+":"+day]++
	return nil
}

func (s *stubStateStore) GetLastTriggeredAt(_ context.Context, userID uuid.UUID, kind proactive.Kind) (time.Time, bool, error) {
	ts, ok := s.last[userID.String()+":"+string(kind)]
	return ts, ok, nil
}

func (s *stubStateStore) SetLastTriggeredAt(_ context.Context, userID uuid.UUID, kind proactive.Kind, at time.Time, _ time.Duration) error {
	s.last[userID.String()+":"+string(kind)] = at
	return nil
}

func (s *stubStateStore) FilterUnseenNewsKeys(_ context.Context, userID uuid.UUID, keys []string) (map[string]bool, error) {
	seen := s.seen[userID.String()]
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		if !seen[k] {
			out[k] = true
		}
	}
	return out, nil
}

func (s *stubStateStore) MarkNewsKeysSeen(_ context.Context, userID uuid.UUID, keys []string, _ time.Duration) error {
	uid := userID.String()
	if s.seen[uid] == nil {
		s.seen[uid] = make(map[string]bool)
	}
	for _, k := range keys {
		s.seen[uid][k] = true
	}
	return nil
}

type dispatchedSignal struct {
	UserID      uuid.UUID
	AssistantID uuid.UUID
	Event       proactive.ProactiveEvent
}

type stubSignaler struct {
	sent []dispatchedSignal
}

func (s *stubSignaler) SignalProactive(_ context.Context, userID, assistantID uuid.UUID, evt proactive.ProactiveEvent) error {
	s.sent = append(s.sent, dispatchedSignal{UserID: userID, AssistantID: assistantID, Event: evt})
	return nil
}

func TestProactiveQuietHoursAndDisabledUserSkip(t *testing.T) {
	u1 := id.New()
	u2 := id.New()
	a1 := id.New()
	a2 := id.New()
	oldTime := time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC)

	dir := &stubDirectory{
		users: []proactive.UserCandidate{
			{ID: u1, Timezone: "Asia/Shanghai", ProactiveEnabled: true},
			{ID: u2, Timezone: "UTC", ProactiveEnabled: false},
		},
		assistants: map[uuid.UUID][]proactive.AssistantCandidate{
			u1: {{ID: a1, Name: "小雪", LastMessageAt: &oldTime}},
			u2: {{ID: a2, Name: "阿明", LastMessageAt: &oldTime}},
		},
	}
	sig := &stubSignaler{}
	// 16:00 UTC = 00:00 Asia/Shanghai (inside quiet hours 23:00-08:00).
	pol := proactive.DefaultPolicy()
	pol.QuietHoursEnabled = true
	svc := proactive.NewService(dir, nil, newStubStateStore(), sig, pol).
		WithClockAndRandom(
			func() time.Time { return time.Date(2026, 12, 3, 16, 0, 0, 0, time.UTC) },
			func() float64 { return 0.0 },
			func(n int) int { return 0 },
		)

	stats, err := svc.RunTick(context.Background())
	require.NoError(t, err)
	require.Equal(t, 2, stats.UsersScanned)
	require.Equal(t, 2, stats.SkippedGate)
	require.Empty(t, sig.sent)
}

func TestProactiveExcludesUnansweredAssistantAndSendsEmptyPayloadSpontaneousChat(t *testing.T) {
	userID := id.New()
	naggingID := id.New()
	eligibleID := id.New()
	oldTime := time.Date(2026, 12, 3, 1, 0, 0, 0, time.UTC)

	dir := &stubDirectory{
		users: []proactive.UserCandidate{
			{ID: userID, Timezone: "Asia/Shanghai", ProactiveEnabled: true},
		},
		assistants: map[uuid.UUID][]proactive.AssistantCandidate{
			userID: {
				{ID: naggingID, Name: "话痨", LastMessageAt: &oldTime},
				{ID: eligibleID, Name: "搭子", LastMessageAt: &oldTime},
			},
		},
		messages: map[uuid.UUID][]proactive.RecentMessage{
			naggingID: {
				{Seq: 1, Role: "user"},
				{Seq: 2, Role: "assistant"},
				{Seq: 3, Role: "assistant"},
			},
			eligibleID: {
				{Seq: 1, Role: "user"},
				{Seq: 2, Role: "assistant"},
			},
		},
	}
	sig := &stubSignaler{}
	// Keep the unanswered-assistant gate enabled for this test only.
	pol := proactive.DefaultPolicy()
	pol.MaxUnansweredAssistant = 2
	// 06:00 UTC = 14:00 Asia/Shanghai (daytime active window).
	svc := proactive.NewService(dir, nil, newStubStateStore(), sig, pol).
		WithClockAndRandom(
			func() time.Time { return time.Date(2026, 12, 3, 6, 0, 0, 0, time.UTC) },
			func() float64 { return 0.1 },
			func(n int) int { return 0 },
		)

	stats, err := svc.RunTick(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, stats.ChatSent)
	require.Len(t, sig.sent, 1)
	require.Equal(t, eligibleID, sig.sent[0].AssistantID)
	require.Equal(t, proactive.KindChat, sig.sent[0].Event.Kind)
	// Spontaneous chat must NOT inject redundant memory summaries (L0 already remembers).
	require.Empty(t, sig.sent[0].Event.PromptPayload)
}

func TestProactiveNewsShareUsesInterestsAndDeduplicatesAcrossTicks(t *testing.T) {
	userID := id.New()
	asstID := id.New()
	oldTime := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

	dir := &stubDirectory{
		users: []proactive.UserCandidate{
			{
				ID:               userID,
				Timezone:         "Asia/Shanghai",
				Interests:        []string{"tech_ai"},
				ProactiveEnabled: true,
			},
		},
		assistants: map[uuid.UUID][]proactive.AssistantCandidate{
			userID: {{ID: asstID, Name: "科技搭子", LastMessageAt: &oldTime}},
		},
	}
	news := &stubNewsFetcher{
		bySource: map[string][]proactive.NewsItem{
			"hackernews": {
				{ID: "hn:1", SourceID: "hackernews", SourceName: "Hacker News", Title: "Breakthrough Open Model", URL: "https://example.com/1"},
			},
			"36kr": {
				{ID: "36kr:2", SourceID: "36kr", SourceName: "36氪", Title: "AI 终端新趋势", URL: "https://example.com/2"},
			},
		},
	}
	state := newStubStateStore()
	sig := &stubSignaler{}

	now := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC) // 12:00 CST
	pol := proactive.DefaultPolicy()
	pol.NewsCooldown = 1 * time.Hour
	pol.ChatProbability = 0.0001 // ensure chat doesn't fire when news is exhausted

	svc := proactive.NewService(dir, news, state, sig, pol).
		WithClockAndRandom(
			func() time.Time { return now },
			func() float64 { return 0.1 },
			func(n int) int { return 0 },
		)

	stats1, err := svc.RunTick(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, stats1.NewsSent)
	require.Len(t, sig.sent, 1)
	require.Equal(t, proactive.KindNewsShare, sig.sent[0].Event.Kind)
	require.Contains(t, sig.sent[0].Event.PromptPayload, "https://example.com/1")

	// Advance past cooldown with identical NewsNow items: all items were already marked seen so no duplicate news share fires.
	now = now.Add(2 * time.Hour)
	stats2, err := svc.RunTick(context.Background())
	require.NoError(t, err)
	require.Equal(t, 0, stats2.NewsSent)
	require.Len(t, sig.sent, 1)
}
