package credit

import (
	"time"

	"github.com/google/uuid"
)

const (
	// USDMicrosPerDollar is the fixed-point scale for all balances and prices:
	// 1 USD = 1,000,000 usd_micros ($0.000001 per unit).
	USDMicrosPerDollar int64 = 1_000_000

	StatusActive = "active"
	StatusFrozen = "frozen"

	KindGrant      = "grant"
	KindUsage      = "usage"
	KindAdjustment = "adjustment"
	KindReversal   = "reversal"

	UsagePlatform = "platform"
	UsageCharged  = "charged"
	UsageVoid     = "void"

	ProductLLM     = "llm.chat"
	ProductSearch  = "search.tavily"
	ProductSandbox = "sandbox.runtime"

	MeterInputTokens  = "input_tokens"
	MeterCachedInput  = "cached_input_tokens"
	MeterOutputTokens = "output_tokens"
	MeterCalls        = "calls"
	MeterSeconds      = "seconds"
)

// Account is the mutable policy record for a user's USD-micros ledger. It deliberately
// contains no balance column: the balance is the balance_after_usd_micros of the newest entry.
type Account struct {
	UserID             uuid.UUID  `json:"user_id"`
	Username           string     `json:"username,omitempty"`
	Email              string     `json:"email,omitempty"`
	BalanceUSDMicros   int64      `json:"balance_usd_micros"`
	ReservedUSDMicros  int64      `json:"reserved_usd_micros"`
	AvailableUSDMicros int64      `json:"available_usd_micros"`
	Status             string     `json:"status"`
	FrozenReason       string     `json:"frozen_reason,omitempty"`
	FrozenAt           *time.Time `json:"frozen_at,omitempty"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// LedgerEntry is an immutable append-only USD-micros movement.
type LedgerEntry struct {
	ID                    int64       `json:"id"`
	UserID                uuid.UUID   `json:"user_id"`
	DeltaUSDMicros        int64       `json:"delta_usd_micros"`
	BalanceAfterUSDMicros int64       `json:"balance_after_usd_micros"`
	Kind                  string      `json:"kind"`
	Reason                string      `json:"reason"`
	ActorID               *uuid.UUID  `json:"actor_id,omitempty"`
	ReferenceType         string      `json:"reference_type,omitempty"`
	ReferenceID           string      `json:"reference_id,omitempty"`
	ReversesEntryID       *int64      `json:"reverses_entry_id,omitempty"`
	IdempotencyKey        string      `json:"idempotency_key"`
	CreatedAt             time.Time   `json:"created_at"`
	AssistantID           *uuid.UUID  `json:"assistant_id,omitempty"`
	AssistantName         string      `json:"assistant_name,omitempty"`
	SourceType            string      `json:"source_type,omitempty"`
	ProductKey            string      `json:"product_key,omitempty"`
	UsageLines            []UsageLine `json:"usage_lines,omitempty"`
}

// LedgerFilter optionally restricts ledger queries by time window and category.
type LedgerFilter struct {
	From     *time.Time
	To       *time.Time
	Category string // "", "llm", "sandbox", "search", "adjustment"
}

// MonthlySummaryTotals aggregates a user's billed usage across one local calendar month.
type MonthlySummaryTotals struct {
	SpendUSDMicros    int64 `json:"spend_usd_micros"`
	TotalTokens       int64 `json:"total_tokens"`
	InputTokens       int64 `json:"input_tokens"`
	CachedInputTokens int64 `json:"cached_input_tokens"`
	OutputTokens      int64 `json:"output_tokens"`
	SandboxSeconds    int64 `json:"sandbox_seconds"`
	SearchCalls       int64 `json:"search_calls"`
}

// DailyUsageBucket is one local calendar day inside a monthly 3D heatmap.
type DailyUsageBucket struct {
	Date              string `json:"date"`
	SpendUSDMicros    int64  `json:"spend_usd_micros"`
	TotalTokens       int64  `json:"total_tokens"`
	InputTokens       int64  `json:"input_tokens"`
	CachedInputTokens int64  `json:"cached_input_tokens"`
	OutputTokens      int64  `json:"output_tokens"`
	SandboxSeconds    int64  `json:"sandbox_seconds"`
	SearchCalls       int64  `json:"search_calls"`
}

// MonthlySummary is the payload for the mobile billing header and monthly 3D heatmap.
type MonthlySummary struct {
	Month   string               `json:"month"`
	Account Account              `json:"account"`
	Totals  MonthlySummaryTotals `json:"totals"`
	Days    []DailyUsageBucket   `json:"days"`
}

// UsageLine is one rated meter line. All monetary values are integer USD micros.
type UsageLine struct {
	Meter            string            `json:"meter"`
	Quantity         int64             `json:"quantity"`
	UnitSize         int64             `json:"unit_size"`
	USDMicrosPerUnit int64             `json:"usd_micros_per_unit"`
	USDMicros        int64             `json:"usd_micros"`
	Dimensions       map[string]string `json:"dimensions,omitempty"`
}

// UsageEvent records the actual provider usage and the resulting USD-micros charge.
type UsageEvent struct {
	ID                uuid.UUID   `json:"id"`
	UserID            uuid.UUID   `json:"user_id"`
	AssistantID       *uuid.UUID  `json:"assistant_id,omitempty"`
	RunID             *uuid.UUID  `json:"run_id,omitempty"`
	ToolCallID        *uuid.UUID  `json:"tool_call_id,omitempty"`
	SourceType        string      `json:"source_type"`
	SourceID          string      `json:"source_id"`
	ProductKey        string      `json:"product_key"`
	PriceBookID       *uuid.UUID  `json:"price_book_id,omitempty"`
	Lines             []UsageLine `json:"lines"`
	HeldUSDMicros     int64       `json:"held_usd_micros"`
	ActualUSDMicros   int64       `json:"actual_usd_micros"`
	OverageUSDMicros  int64       `json:"overage_usd_micros"`
	UnbilledUSDMicros int64       `json:"unbilled_usd_micros"`
	Status            string      `json:"status"`
	OccurredAt        time.Time   `json:"occurred_at"`
	LedgerEntryID     *int64      `json:"ledger_entry_id,omitempty"`
	IdempotencyKey    string      `json:"idempotency_key"`
	CreatedAt         time.Time   `json:"created_at"`
}

// ProductPolicy controls whether a product can overdraw and whether it is time-based.
type ProductPolicy struct {
	ProductKey     string `json:"product_key"`
	TimeBased      bool   `json:"time_based"`
	AllowOverdraft bool   `json:"allow_overdraft"`
}

// Price is one USD-micros rate in a versioned price book.
type Price struct {
	ID               uuid.UUID         `json:"id"`
	PriceBookID      uuid.UUID         `json:"price_book_id"`
	ProductKey       string            `json:"product_key"`
	Meter            string            `json:"meter"`
	Dimensions       map[string]string `json:"dimensions"`
	UnitSize         int64             `json:"unit_size"`
	USDMicrosPerUnit int64             `json:"usd_micros_per_unit"`
}

// PriceBook is a versioned, publishable set of prices.
type PriceBook struct {
	ID            uuid.UUID  `json:"id"`
	Version       int        `json:"version"`
	Status        string     `json:"status"`
	EffectiveFrom time.Time  `json:"effective_from"`
	CreatedBy     *uuid.UUID `json:"created_by,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

// Hold is a reservation of available USD micros, used by the time-based sandbox.
type Hold struct {
	ID              uuid.UUID `json:"id"`
	UserID          uuid.UUID `json:"user_id"`
	AmountUSDMicros int64     `json:"amount_usd_micros"`
	Status          string    `json:"status"`
	ReferenceType   string    `json:"reference_type"`
	ReferenceID     string    `json:"reference_id"`
	ExpiresAt       time.Time `json:"expires_at"`
	CreatedAt       time.Time `json:"created_at"`
}

// SandboxSegment is one running interval of a sandbox.
type SandboxSegment struct {
	ID           uuid.UUID  `json:"id"`
	UserID       uuid.UUID  `json:"user_id"`
	AssistantID  uuid.UUID  `json:"assistant_id"`
	SandboxID    uuid.UUID  `json:"sandbox_id"`
	TemplateID   string     `json:"template_id"`
	StartedAt    time.Time  `json:"started_at"`
	LastBilledAt time.Time  `json:"last_billed_at"`
	EndedAt      *time.Time `json:"ended_at,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}
