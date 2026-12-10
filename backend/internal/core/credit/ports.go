package credit

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Repository persists the append-only USD-micros ledger and its derived views.
type Repository interface {
	EnsureAccount(ctx context.Context, userID uuid.UUID) error
	GetAccount(ctx context.Context, userID uuid.UUID) (Account, error)
	ListAccounts(ctx context.Context, query string, limit, offset int) ([]Account, int, error)
	ListLedger(ctx context.Context, userID uuid.UUID, limit, offset int) ([]LedgerEntry, error)
	ListLedgerFiltered(ctx context.Context, userID uuid.UUID, filter LedgerFilter, limit, offset int) ([]LedgerEntry, error)
	ListDailyUsage(ctx context.Context, userID uuid.UUID, fromUTC, toUTC time.Time, tzOffsetMinutes int) ([]DailyUsageBucket, error)
	ListUsage(ctx context.Context, userID uuid.UUID, limit, offset int) ([]UsageEvent, error)

	ApplyDelta(ctx context.Context, in ApplyDeltaInput) (LedgerEntry, error)
	ApplyUsage(ctx context.Context, in ApplyUsageInput) (UsageResult, error)
	InsertUsageEvent(ctx context.Context, ev UsageEvent) error

	ActivePriceBook(ctx context.Context) (PriceBook, []Price, error)
	GetPriceBook(ctx context.Context, id uuid.UUID) (PriceBook, []Price, error)
	ListPriceBooks(ctx context.Context) ([]PriceBook, error)
	CreatePriceBook(ctx context.Context, in CreatePriceBookInput) (PriceBook, error)
	PublishPriceBook(ctx context.Context, id uuid.UUID, actorID uuid.UUID) (PriceBook, error)
	ListProducts(ctx context.Context) ([]ProductPolicy, error)

	Hold(ctx context.Context, in HoldInput) error
	ReleaseHold(ctx context.Context, holdID uuid.UUID, status string) error
	ExpireHolds(ctx context.Context) (int, error)

	OpenSandboxSegment(ctx context.Context, seg SandboxSegment) error
	CloseSandboxSegment(ctx context.Context, sandboxID uuid.UUID, at time.Time) error
	ListOpenSandboxSegments(ctx context.Context, limit int) ([]SandboxSegment, error)
	MarkSandboxSegmentBilled(ctx context.Context, id uuid.UUID, lastBilledAt, at time.Time) error
}

// ApplyDeltaInput is an admin grant/adjustment/reversal. DeltaUSDMicros is signed;
// the repository never accepts a target balance.
type ApplyDeltaInput struct {
	UserID          uuid.UUID
	DeltaUSDMicros  int64
	Kind            string
	Reason          string
	ActorID         *uuid.UUID
	ReferenceType   string
	ReferenceID     string
	ReversesEntryID *int64
	AllowNegative   bool
	IdempotencyKey  string
}

// ApplyUsageInput records actual provider usage in USD micros. AllowNegative=true is used by
// model/search requests, which cannot be stopped after they are sent.
type ApplyUsageInput struct {
	UserID          uuid.UUID
	ActualUSDMicros int64
	AllowNegative   bool
	Reason          string
	ReferenceType   string
	ReferenceID     string
	IdempotencyKey  string
}

// UsageResult is the outcome of one usage charge in USD micros.
type UsageResult struct {
	ChargedUSDMicros      int64
	UnbilledUSDMicros     int64
	BalanceAfterUSDMicros int64
	EntryID               *int64
}

// HoldInput reserves available USD micros for a time-based sandbox interval.
type HoldInput struct {
	ID              uuid.UUID
	UserID          uuid.UUID
	AmountUSDMicros int64
	ReferenceType   string
	ReferenceID     string
	ExpiresAt       time.Time
}

// CreatePriceBookInput creates a draft price book and its complete price set.
// If Version <= 0, the repository automatically assigns MAX(version) + 1.
type CreatePriceBookInput struct {
	Version       int
	EffectiveFrom time.Time
	CreatedBy     uuid.UUID
	Prices        []PriceInput
}

// PriceInput is one USD-micros rate.
type PriceInput struct {
	ProductKey       string            `json:"product_key"`
	Meter            string            `json:"meter"`
	Dimensions       map[string]string `json:"dimensions,omitempty"`
	UnitSize         int64             `json:"unit_size"`
	USDMicrosPerUnit int64             `json:"usd_micros_per_unit"`
}
