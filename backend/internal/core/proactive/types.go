package proactive

import (
	"time"

	"github.com/google/uuid"
)

// Kind classifies a proactive friend wakeup dispatched by the coordinator.
type Kind string

const (
	KindChat      Kind = "proactive_chat"
	KindNewsShare Kind = "proactive_news"
)

// NewsItem is one trending headline fetched from the self-hosted NewsNow service.
type NewsItem struct {
	ID          string    `json:"id"`
	SourceID    string    `json:"source_id"`
	SourceName  string    `json:"source_name"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	MobileURL   string    `json:"mobile_url,omitempty"`
	PublishedAt time.Time `json:"published_at,omitempty"`
}

// EffectiveURL prefers mobile URL when available, falling back to desktop URL.
func (n NewsItem) EffectiveURL() string {
	if n.MobileURL != "" {
		return n.MobileURL
	}
	return n.URL
}

// UserCandidate carries minimal user preferences required for zero-token proactive gating.
type UserCandidate struct {
	ID               uuid.UUID
	Timezone         string
	Interests        []string
	ProactiveEnabled bool
}

// AssistantCandidate represents one non-archived assistant owned by a user.
type AssistantCandidate struct {
	ID            uuid.UUID
	Name          string
	Busy          bool
	LastSeq       int64
	UnreadCount   int64
	LastMessageAt *time.Time
}

// RecentMessage is a lightweight tail message inspected for unanswered-outreach backoff.
type RecentMessage struct {
	Seq       int64
	Role      string
	CreatedAt time.Time
}

// ProactiveEvent is the signal payload delivered into an assistant's durable Agent Loop.
type ProactiveEvent struct {
	Kind          Kind
	Name          string
	PromptPayload string
	TriggeredAt   time.Time
}

// Policy defines deterministic quiet-hours, anti-spam, and randomness guardrails.
type Policy struct {
	QuietHoursEnabled      bool          // When false, proactive messages may be sent at any local hour
	QuietStartHour         int           // Local hour when quiet hours begin (default 23)
	QuietEndHour           int           // Local hour when quiet hours end (default 8)
	MinIdleSinceLastMsg    time.Duration // Minimum silence across user's chats before proactive outreach (default 15m)
	MaxDailyProactive      int           // Max total proactive outreaches per user per local day (default 12)
	MaxUnansweredAssistant int           // Exclude an assistant after N trailing messages without a user reply; 0 disables
	ChatCooldown           time.Duration // Min interval between spontaneous chat check-ins (default 40m)
	NewsCooldown           time.Duration // Min interval between NewsNow interest shares (default 1h)
	ChatProbability        float64       // Roll probability per eligible tick for spontaneous chat (default 0.65)
	NewsProbability        float64       // Roll probability per eligible tick for interest news share (default 0.75)
	NewsCandidateLimit     int           // Number of fresh NewsNow candidates handed to the chosen friend (default 5)
	NewsDedupTTL           time.Duration // How long a news URL/ID is suppressed from re-sharing (default 14 days)
}

// DefaultPolicy returns lively WeChat-friend defaults so users regularly hear from their assistants.
func DefaultPolicy() Policy {
	return Policy{
		QuietHoursEnabled:      false,
		QuietStartHour:         23,
		QuietEndHour:           8,
		MinIdleSinceLastMsg:    15 * time.Minute,
		MaxDailyProactive:      12,
		MaxUnansweredAssistant: 0,
		ChatCooldown:           40 * time.Minute,
		NewsCooldown:           time.Hour,
		ChatProbability:        0.65,
		NewsProbability:        0.75,
		NewsCandidateLimit:     5,
		NewsDedupTTL:           14 * 24 * time.Hour,
	}
}

// DispatchStats summarizes one periodic proactive scan tick.
type DispatchStats struct {
	UsersScanned int `json:"users_scanned"`
	SkippedGate  int `json:"skipped_gate"`
	ChatSent     int `json:"chat_sent"`
	NewsSent     int `json:"news_sent"`
	Errors       int `json:"errors"`
}
