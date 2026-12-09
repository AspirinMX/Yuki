package credit

import (
	"time"

	"github.com/google/uuid"
)

const (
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

// Account is the mutable policy record for a user's credit ledger. It deliberately
// contains no balance column: the balance is the balance_after of the newest entry.
type Account struct {
	UserID       uuid.UUID  `json:"user_id"`
	Username     string     `json:"username,omitempty"`
	Email        string     `json:"email,omitempty"`
	Balance      int64      `json:"balance"`
	Reserved     int64      `json:"reserved"`
	Available    int64      `json:"available"`
	Status       string     `json:"status"`
	FrozenReason string     `json:"frozen_reason,omitempty"`
	FrozenAt     *time.Time `json:"frozen_at,omitempty"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// LedgerEntry is an immutable append-only credit movement.
type LedgerEntry struct {
	ID              int64      `json:"id"`
	UserID          uuid.UUID  `json:"user_id"`
	Delta           int64      `json:"delta"`
	BalanceAfter    int64      `json:"balance_after"`
	Kind            string     `json:"kind"`
	Reason          string     `json:"reason"`
	ActorID         *uuid.UUID `json:"actor_id,omitempty"`
	ReferenceType   string     `json:"reference_type,omitempty"`
	ReferenceID     string     `json:"reference_id,omitempty"`
	ReversesEntryID *int64     `json:"reverses_entry_id,omitempty"`
	IdempotencyKey  string     `json:"idempotency_key"`
	CreatedAt       time.Time  `json:"created_at"`
}

// UsageLine is one rated meter line. All values are integer credits.
type UsageLine struct {
	Meter          string            `json:"meter"`
	Quantity       int64             `json:"quantity"`
	UnitSize       int64             `json:"unit_size"`
	CreditsPerUnit int64             `json:"credits_per_unit"`
	Credits        int64             `json:"credits"`
	Dimensions     map[string]string `json:"dimensions,omitempty"`
}

// UsageEvent records the actual provider usage and the resulting charge.
type UsageEvent struct {
	ID              uuid.UUID   `json:"id"`
	UserID          uuid.UUID   `json:"user_id"`
	AssistantID     *uuid.UUID  `json:"assistant_id,omitempty"`
	RunID           *uuid.UUID  `json:"run_id,omitempty"`
	ToolCallID      *uuid.UUID  `json:"tool_call_id,omitempty"`
	SourceType      string      `json:"source_type"`
	SourceID        string      `json:"source_id"`
	ProductKey      string      `json:"product_key"`
	PriceBookID     *uuid.UUID  `json:"price_book_id,omitempty"`
	Lines           []UsageLine `json:"lines"`
	HeldCredits     int64       `json:"held_credits"`
	ActualCredits   int64       `json:"actual_credits"`
	OverageCredits  int64       `json:"overage_credits"`
	UnbilledCredits int64       `json:"unbilled_credits"`
	Status          string      `json:"status"`
	OccurredAt      time.Time   `json:"occurred_at"`
	LedgerEntryID   *int64      `json:"ledger_entry_id,omitempty"`
	IdempotencyKey  string      `json:"idempotency_key"`
	CreatedAt       time.Time   `json:"created_at"`
}

// ProductPolicy controls whether a product can overdraw and whether it is time-based.
type ProductPolicy struct {
	ProductKey     string `json:"product_key"`
	TimeBased      bool   `json:"time_based"`
	AllowOverdraft bool   `json:"allow_overdraft"`
}

// Price is one integer-credit rate in a versioned price book.
type Price struct {
	ID             uuid.UUID         `json:"id"`
	PriceBookID    uuid.UUID         `json:"price_book_id"`
	ProductKey     string            `json:"product_key"`
	Meter          string            `json:"meter"`
	Dimensions     map[string]string `json:"dimensions"`
	UnitSize       int64             `json:"unit_size"`
	CreditsPerUnit int64             `json:"credits_per_unit"`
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

// Hold is a reservation of available credits, used by the time-based sandbox.
type Hold struct {
	ID            uuid.UUID `json:"id"`
	UserID        uuid.UUID `json:"user_id"`
	Amount        int64     `json:"amount"`
	Status        string    `json:"status"`
	ReferenceType string    `json:"reference_type"`
	ReferenceID   string    `json:"reference_id"`
	ExpiresAt     time.Time `json:"expires_at"`
	CreatedAt     time.Time `json:"created_at"`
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
