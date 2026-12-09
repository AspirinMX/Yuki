package credit

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Repository persists the append-only credit ledger and its derived views.
type Repository interface {
	EnsureAccount(ctx context.Context, userID uuid.UUID) error
	GetAccount(ctx context.Context, userID uuid.UUID) (Account, error)
	ListAccounts(ctx context.Context, query string, limit, offset int) ([]Account, int, error)
	ListLedger(ctx context.Context, userID uuid.UUID, limit, offset int) ([]LedgerEntry, error)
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

// ApplyDeltaInput is an admin grant/adjustment/reversal. Delta is signed; the
// repository never accepts a target balance.
type ApplyDeltaInput struct {
	UserID          uuid.UUID
	Delta           int64
	Kind            string
	Reason          string
	ActorID         *uuid.UUID
	ReferenceType   string
	ReferenceID     string
	ReversesEntryID *int64
	AllowNegative   bool
	IdempotencyKey  string
}

// ApplyUsageInput records actual provider usage. AllowNegative=true is used by
// model/search requests, which cannot be stopped after they are sent.
type ApplyUsageInput struct {
	UserID         uuid.UUID
	Actual         int64
	AllowNegative  bool
	Reason         string
	ReferenceType  string
	ReferenceID    string
	IdempotencyKey string
}

// UsageResult is the outcome of one usage charge.
type UsageResult struct {
	Charged      int64
	Unbilled     int64
	BalanceAfter int64
	EntryID      *int64
}

// HoldInput reserves available credits for a time-based sandbox interval.
type HoldInput struct {
	ID            uuid.UUID
	UserID        uuid.UUID
	Amount        int64
	ReferenceType string
	ReferenceID   string
	ExpiresAt     time.Time
}

// CreatePriceBookInput creates a draft price book and its complete price set.
type CreatePriceBookInput struct {
	Version       int
	EffectiveFrom time.Time
	CreatedBy     uuid.UUID
	Prices        []PriceInput
}

// PriceInput is one integer-credit rate.
type PriceInput struct {
	ProductKey     string            `json:"product_key"`
	Meter          string            `json:"meter"`
	Dimensions     map[string]string `json:"dimensions,omitempty"`
	UnitSize       int64             `json:"unit_size"`
	CreditsPerUnit int64             `json:"credits_per_unit"`
}
