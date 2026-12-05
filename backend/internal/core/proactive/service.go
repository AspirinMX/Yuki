package proactive

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Service orchestrates user-level WeChat-friend proactive outreach:
//   - Zero-token deterministic gates (quiet hours, daily cap, recent chat idle check, unanswered backoff)
//   - Randomly picks ONE eligible assistant per user (never bombards from multiple assistants at once)
//   - Spontaneous check-in (KindChat): triggers cleanly with NO extra memory dump (L0 already remembers)
//   - Interest news share (KindNewsShare): reads shared Redis-cached NewsNow feeds matching user interests
//     (zero Tavily cost) with per-user 14-day deduplication.
type Service struct {
	dir       UserDirectory
	news      NewsFetcher
	state     StateStore
	signaler  LoopSignaler
	policy    Policy
	nowFunc   func() time.Time
	randFloat func() float64
	randIntn  func(int) int
}

// NewService constructs a proactive coordinator.
func NewService(dir UserDirectory, news NewsFetcher, state StateStore, signaler LoopSignaler, policy Policy) *Service {
	def := DefaultPolicy()
	if policy.MaxDailyProactive <= 0 {
		policy.MaxDailyProactive = def.MaxDailyProactive
	}
	if policy.MaxUnansweredAssistant < 0 {
		policy.MaxUnansweredAssistant = def.MaxUnansweredAssistant
	}
	if policy.MinIdleSinceLastMsg <= 0 {
		policy.MinIdleSinceLastMsg = def.MinIdleSinceLastMsg
	}
	if policy.ChatCooldown <= 0 {
		policy.ChatCooldown = def.ChatCooldown
	}
	if policy.NewsCooldown <= 0 {
		policy.NewsCooldown = def.NewsCooldown
	}
	if policy.ChatProbability <= 0 {
		policy.ChatProbability = def.ChatProbability
	}
	if policy.NewsProbability <= 0 {
		policy.NewsProbability = def.NewsProbability
	}
	if policy.NewsCandidateLimit <= 0 {
		policy.NewsCandidateLimit = def.NewsCandidateLimit
	}
	if policy.NewsDedupTTL <= 0 {
		policy.NewsDedupTTL = def.NewsDedupTTL
	}
	if policy.QuietStartHour == 0 && policy.QuietEndHour == 0 {
		policy.QuietStartHour = def.QuietStartHour
		policy.QuietEndHour = def.QuietEndHour
	}

	return &Service{
		dir:       dir,
		news:      news,
		state:     state,
		signaler:  signaler,
		policy:    policy,
		nowFunc:   func() time.Time { return time.Now().UTC() },
		randFloat: rand.Float64,
		randIntn:  rand.IntN,
	}
}

// WithClockAndRandom overrides time and RNG for deterministic unit tests.
func (s *Service) WithClockAndRandom(nowFn func() time.Time, floatFn func() float64, intnFn func(int) int) *Service {
	if nowFn != nil {
		s.nowFunc = nowFn
	}
	if floatFn != nil {
		s.randFloat = floatFn
	}
	if intnFn != nil {
		s.randIntn = intnFn
	}
	return s
}

// RunTick scans active users in batches and dispatches at most one proactive outreach per eligible user.
func (s *Service) RunTick(ctx context.Context) (DispatchStats, error) {
	var stats DispatchStats
	if s == nil || s.dir == nil || s.state == nil || s.signaler == nil {
		return stats, nil
	}

	const batchSize = 100
	for offset := 0; ; offset += batchSize {
		users, err := s.dir.ListActiveUsers(ctx, batchSize, offset)
		if err != nil {
			return stats, fmt.Errorf("list active users: %w", err)
		}
		if len(users) == 0 {
			break
		}
		for _, user := range users {
			stats.UsersScanned++
			kind, err := s.evaluateUser(ctx, user)
			if err != nil {
				stats.Errors++
				continue
			}
			switch kind {
			case KindChat:
				stats.ChatSent++
			case KindNewsShare:
				stats.NewsSent++
			default:
				stats.SkippedGate++
			}
		}
		if len(users) < batchSize {
			break
		}
	}
	return stats, nil
}

func (s *Service) evaluateUser(ctx context.Context, user UserCandidate) (Kind, error) {
	if !user.ProactiveEnabled {
		return "", nil
	}

	nowUTC := s.nowFunc().UTC()
	loc := loadTimezone(user.Timezone)
	localNow := nowUTC.In(loc)

	// Gate 1: Optional quiet hours (disabled by default so the assistant can reach
	// the user at any local hour).
	if s.policy.QuietHoursEnabled && isQuietHour(localNow.Hour(), s.policy.QuietStartHour, s.policy.QuietEndHour) {
		return "", nil
	}

	// Gate 2: Daily per-user proactive cap (zero token cost).
	dayKey := localNow.Format("2006-01-02")
	dailyCount, err := s.state.GetDailyCount(ctx, user.ID, dayKey)
	if err != nil {
		return "", err
	}
	if dailyCount >= s.policy.MaxDailyProactive {
		return "", nil
	}

	// Gate 3: Load user's active assistants and check user-wide recency + per-assistant unanswered backoff.
	assistants, err := s.dir.ListUserAssistants(ctx, user.ID)
	if err != nil {
		return "", err
	}
	if len(assistants) == 0 {
		return "", nil
	}

	// Don't interrupt if the user was chatting with any assistant very recently.
	for _, a := range assistants {
		if a.LastMessageAt != nil && nowUTC.Sub(*a.LastMessageAt) < s.policy.MinIdleSinceLastMsg {
			return "", nil
		}
	}

	eligible := make([]AssistantCandidate, 0, len(assistants))
	for _, a := range assistants {
		if a.Busy {
			continue
		}
		if s.policy.MaxUnansweredAssistant > 0 {
			recent, err := s.dir.ListRecentMessages(ctx, user.ID, a.ID, s.policy.MaxUnansweredAssistant+1)
			if err != nil {
				continue
			}
			if countTrailingAssistantMessages(recent) >= s.policy.MaxUnansweredAssistant {
				continue
			}
		}
		eligible = append(eligible, a)
	}
	if len(eligible) == 0 {
		return "", nil
	}

	// Pick ONE random eligible friend for this user.
	chosen := eligible[s.randIntn(len(eligible))]

	// Path A: Interest-based NewsNow sharing (zero Tavily cost, deduped per user).
	interests := NormalizeInterests(user.Interests)
	if s.news != nil && len(interests) > 0 && s.cooldownElapsed(ctx, user.ID, KindNewsShare, nowUTC, s.policy.NewsCooldown) {
		if s.randFloat() < s.policy.NewsProbability {
			fresh, keys := s.pickFreshNews(ctx, user.ID, interests)
			if len(fresh) > 0 {
				evt := ProactiveEvent{
					Kind:          KindNewsShare,
					Name:          "news_share",
					PromptPayload: formatNewsCandidatesPayload(fresh),
					TriggeredAt:   nowUTC,
				}
				if err := s.signaler.SignalProactive(ctx, user.ID, chosen.ID, evt); err != nil {
					return "", err
				}
				_ = s.state.MarkNewsKeysSeen(ctx, user.ID, keys, s.policy.NewsDedupTTL)
				_ = s.state.IncrDailyCount(ctx, user.ID, dayKey, 36*time.Hour)
				_ = s.state.SetLastTriggeredAt(ctx, user.ID, KindNewsShare, nowUTC, 48*time.Hour)
				return KindNewsShare, nil
			}
		}
	}

	// Path B: Spontaneous random friend check-in (NO extra memory injection — L0 already remembers).
	if s.cooldownElapsed(ctx, user.ID, KindChat, nowUTC, s.policy.ChatCooldown) {
		if s.randFloat() < s.policy.ChatProbability {
			evt := ProactiveEvent{
				Kind:        KindChat,
				Name:        "spontaneous_chat",
				TriggeredAt: nowUTC,
			}
			if err := s.signaler.SignalProactive(ctx, user.ID, chosen.ID, evt); err != nil {
				return "", err
			}
			_ = s.state.IncrDailyCount(ctx, user.ID, dayKey, 36*time.Hour)
			_ = s.state.SetLastTriggeredAt(ctx, user.ID, KindChat, nowUTC, 48*time.Hour)
			return KindChat, nil
		}
	}

	return "", nil
}

func (s *Service) cooldownElapsed(ctx context.Context, userID uuid.UUID, kind Kind, now time.Time, cooldown time.Duration) bool {
	last, ok, err := s.state.GetLastTriggeredAt(ctx, userID, kind)
	if err != nil || !ok {
		return true
	}
	return now.Sub(last) >= cooldown
}

func (s *Service) pickFreshNews(ctx context.Context, userID uuid.UUID, interests []string) ([]NewsItem, []string) {
	sources := NewsSourcesForInterests(interests)
	if len(sources) == 0 {
		return nil, nil
	}

	// Shuffle sources and sample up to 3 so each tick stays fast and varies across platforms.
	shuffled := append([]string(nil), sources...)
	for i := len(shuffled) - 1; i > 0; i-- {
		j := s.randIntn(i + 1)
		shuffled[i], shuffled[j] = shuffled[j], shuffled[i]
	}
	if len(shuffled) > 3 {
		shuffled = shuffled[:3]
	}

	seenBatch := make(map[string]struct{})
	var candidates []NewsItem
	var candidateKeys []string
	for _, src := range shuffled {
		items, err := s.news.FetchSource(ctx, src)
		if err != nil || len(items) == 0 {
			continue
		}
		limitPerSrc := min(len(items), 6)
		for _, item := range items[:limitPerSrc] {
			key := newsDedupKey(item)
			if key == "" {
				continue
			}
			if _, dup := seenBatch[key]; dup {
				continue
			}
			seenBatch[key] = struct{}{}
			candidates = append(candidates, item)
			candidateKeys = append(candidateKeys, key)
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}

	unseenMap, err := s.state.FilterUnseenNewsKeys(ctx, userID, candidateKeys)
	if err != nil {
		return nil, nil
	}

	var fresh []NewsItem
	var freshKeys []string
	for i, item := range candidates {
		key := candidateKeys[i]
		if !unseenMap[key] {
			continue
		}
		fresh = append(fresh, item)
		freshKeys = append(freshKeys, key)
		if len(fresh) >= s.policy.NewsCandidateLimit {
			break
		}
	}
	return fresh, freshKeys
}

func newsDedupKey(item NewsItem) string {
	if u := strings.TrimSpace(item.URL); u != "" {
		return u
	}
	return strings.TrimSpace(item.ID)
}

func formatNewsCandidatesPayload(items []NewsItem) string {
	var sb strings.Builder
	for i, item := range items {
		sb.WriteString(fmt.Sprintf("%d. [%s] %s — %s\n", i+1, item.SourceName, item.Title, item.EffectiveURL()))
	}
	return strings.TrimSpace(sb.String())
}

func countTrailingAssistantMessages(msgs []RecentMessage) int {
	count := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		role := msgs[i].Role
		if role == "user" {
			break
		}
		if role == "assistant" {
			count++
		}
	}
	return count
}

func isQuietHour(hour, start, end int) bool {
	if start == end {
		return false
	}
	if start > end {
		// Overnight quiet range, e.g. 23:00 -> 08:00
		return hour >= start || hour < end
	}
	return hour >= start && hour < end
}

func loadTimezone(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}
