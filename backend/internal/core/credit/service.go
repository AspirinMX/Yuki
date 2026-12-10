package credit

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/pkg/id"
)

const maxInt64 = int64(^uint64(0) >> 1)

// Service owns credit pricing, ledger writes and usage events. It never exposes
// a "set balance" operation; every balance change is a signed ledger delta.
type Service struct {
	repo Repository

	mu       sync.RWMutex
	cached   *pricer
	cachedAt time.Time
	ttl      time.Duration
	now      func() time.Time
}

// NewService constructs a credit service.
func NewService(repo Repository) *Service {
	return &Service{repo: repo, ttl: 5 * time.Second, now: time.Now}
}

// WithCacheTTL overrides the price-book cache TTL (primarily for tests).
func (s *Service) WithCacheTTL(ttl time.Duration) *Service {
	if ttl > 0 {
		s.ttl = ttl
	}
	return s
}

// WithClock overrides the clock (primarily for tests).
func (s *Service) WithClock(now func() time.Time) *Service {
	if now != nil {
		s.now = now
	}
	return s
}

// Account returns the derived balance, reserved and available credits.
func (s *Service) Account(ctx context.Context, userID uuid.UUID) (Account, error) {
	if err := s.repo.EnsureAccount(ctx, userID); err != nil {
		return Account{}, err
	}
	return s.repo.GetAccount(ctx, userID)
}

// ListAccounts returns admin account rows with derived balances.
func (s *Service) ListAccounts(ctx context.Context, query string, limit, offset int) ([]Account, int, error) {
	return s.repo.ListAccounts(ctx, query, limit, offset)
}

// ListLedger returns a user's immutable ledger entries.
func (s *Service) ListLedger(ctx context.Context, userID uuid.UUID, limit, offset int) ([]LedgerEntry, error) {
	return s.repo.ListLedger(ctx, userID, limit, offset)
}

// ListLedgerFiltered returns a user's ledger entries with optional month/category filtering
// and associated usage details.
func (s *Service) ListLedgerFiltered(ctx context.Context, userID uuid.UUID, month string, tzOffsetMinutes int, category string, limit, offset int) ([]LedgerEntry, error) {
	tz := clampTZOffset(tzOffsetMinutes)
	filter := LedgerFilter{Category: strings.TrimSpace(strings.ToLower(category))}
	switch filter.Category {
	case "", "llm", "sandbox", "search", "adjustment":
	default:
		return nil, fmt.Errorf("%w: unsupported category %q", ErrInvalidDelta, filter.Category)
	}
	if strings.TrimSpace(month) != "" {
		_, fromUTC, toUTC, _, err := parseMonthWindow(month, tz, s.now())
		if err != nil {
			return nil, err
		}
		filter.From = &fromUTC
		filter.To = &toUTC
	}
	return s.repo.ListLedgerFiltered(ctx, userID, filter, limit, offset)
}

// MonthlySummary returns the user's current account snapshot, monthly totals, and
// per-day usage buckets for every calendar day of the requested month (in the client's timezone).
func (s *Service) MonthlySummary(ctx context.Context, userID uuid.UUID, month string, tzOffsetMinutes int) (MonthlySummary, error) {
	tz := clampTZOffset(tzOffsetMinutes)
	normalizedMonth, fromUTC, toUTC, startLocal, err := parseMonthWindow(month, tz, s.now())
	if err != nil {
		return MonthlySummary{}, err
	}
	acct, err := s.Account(ctx, userID)
	if err != nil {
		return MonthlySummary{}, err
	}
	rawDays, err := s.repo.ListDailyUsage(ctx, userID, fromUTC, toUTC, tz)
	if err != nil {
		return MonthlySummary{}, err
	}
	byDate := make(map[string]DailyUsageBucket, len(rawDays))
	for _, d := range rawDays {
		byDate[d.Date] = d
	}

	daysInMonth := time.Date(startLocal.Year(), startLocal.Month()+1, 0, 0, 0, 0, 0, startLocal.Location()).Day()
	days := make([]DailyUsageBucket, 0, daysInMonth)
	var totals MonthlySummaryTotals
	for day := 1; day <= daysInMonth; day++ {
		dateStr := time.Date(startLocal.Year(), startLocal.Month(), day, 0, 0, 0, 0, startLocal.Location()).Format("2006-01-02")
		bucket := byDate[dateStr]
		bucket.Date = dateStr
		bucket.TotalTokens = bucket.InputTokens + bucket.CachedInputTokens + bucket.OutputTokens
		days = append(days, bucket)

		totals.SpendUSDMicros += bucket.SpendUSDMicros
		totals.InputTokens += bucket.InputTokens
		totals.CachedInputTokens += bucket.CachedInputTokens
		totals.OutputTokens += bucket.OutputTokens
		totals.TotalTokens += bucket.TotalTokens
		totals.SandboxSeconds += bucket.SandboxSeconds
		totals.SearchCalls += bucket.SearchCalls
	}

	return MonthlySummary{
		Month:   normalizedMonth,
		Account: acct,
		Totals:  totals,
		Days:    days,
	}, nil
}

func clampTZOffset(minutes int) int {
	if minutes < -720 {
		return -720
	}
	if minutes > 840 {
		return 840
	}
	return minutes
}

func parseMonthWindow(month string, tzOffsetMinutes int, now time.Time) (string, time.Time, time.Time, time.Time, error) {
	loc := time.FixedZone("client", tzOffsetMinutes*60)
	trimmed := strings.TrimSpace(month)
	if trimmed == "" {
		trimmed = now.In(loc).Format("2006-01")
	}
	startLocal, err := time.ParseInLocation("2006-01", trimmed, loc)
	if err != nil {
		return "", time.Time{}, time.Time{}, time.Time{}, fmt.Errorf("%w: month must be YYYY-MM", ErrInvalidDelta)
	}
	endLocal := startLocal.AddDate(0, 1, 0)
	return startLocal.Format("2006-01"), startLocal.UTC(), endLocal.UTC(), startLocal, nil
}

// ListUsage returns a user's rated usage events.
func (s *Service) ListUsage(ctx context.Context, userID uuid.UUID, limit, offset int) ([]UsageEvent, error) {
	return s.repo.ListUsage(ctx, userID, limit, offset)
}

// AuthorizeLLM checks that an account is active and that all three token meters
// have a price before a model request is sent. It does not require a positive
// balance: model requests are allowed to overdraw.
func (s *Service) AuthorizeLLM(ctx context.Context, userID uuid.UUID, model string) error {
	if err := s.EnsureActive(ctx, userID); err != nil {
		return err
	}
	p, err := s.pricer(ctx)
	if err != nil {
		return err
	}
	dims := map[string]string{"model_id": model}
	for _, meter := range []string{MeterInputTokens, MeterCachedInput, MeterOutputTokens} {
		if _, ok := p.find(ProductLLM, meter, dims); !ok {
			return fmt.Errorf("%w: %s/%s model=%s", ErrPriceMissing, ProductLLM, meter, model)
		}
	}
	return nil
}

// AuthorizeSearch checks that search is priced and the account is active before
// the Tavily request is sent.
func (s *Service) AuthorizeSearch(ctx context.Context, userID uuid.UUID, operation string) error {
	if err := s.EnsureActive(ctx, userID); err != nil {
		return err
	}
	p, err := s.pricer(ctx)
	if err != nil {
		return err
	}
	if _, ok := p.find(ProductSearch, MeterCalls, map[string]string{"operation": operation}); !ok {
		return fmt.Errorf("%w: %s/%s operation=%s", ErrPriceMissing, ProductSearch, MeterCalls, operation)
	}
	return nil
}

// EnsureActive rejects new work for frozen accounts. Zero balance is still active:
// model/search requests are allowed to overdraw, sandbox ticks are not.
func (s *Service) EnsureActive(ctx context.Context, userID uuid.UUID) error {
	acct, err := s.Account(ctx, userID)
	if err != nil {
		return err
	}
	if acct.Status == StatusFrozen {
		return ErrFrozen
	}
	return nil
}

// AdminDelta is the only admin write path. DeltaUSDMicros is signed; a target balance is
// never accepted. Ordinary negative adjustments cannot go below zero or reserved.
func (s *Service) AdminDelta(ctx context.Context, in ApplyDeltaInput) (LedgerEntry, error) {
	if in.DeltaUSDMicros == 0 {
		return LedgerEntry{}, fmt.Errorf("%w: delta_usd_micros must be non-zero", ErrInvalidDelta)
	}
	if strings.TrimSpace(in.Reason) == "" {
		return LedgerEntry{}, fmt.Errorf("%w: reason is required", ErrInvalidDelta)
	}
	if strings.TrimSpace(in.IdempotencyKey) == "" {
		return LedgerEntry{}, fmt.Errorf("%w: request_id is required", ErrInvalidDelta)
	}
	switch in.Kind {
	case KindGrant, KindAdjustment, KindReversal:
	default:
		return LedgerEntry{}, fmt.Errorf("%w: kind must be grant, adjustment or reversal", ErrInvalidDelta)
	}
	if in.DeltaUSDMicros < 0 && !in.AllowNegative && in.Kind == KindGrant {
		return LedgerEntry{}, fmt.Errorf("%w: grant must be positive", ErrInvalidDelta)
	}
	return s.repo.ApplyDelta(ctx, in)
}

// LLMChargeInput is one completed Responses API call.
type LLMChargeInput struct {
	UserID       uuid.UUID
	AssistantID  *uuid.UUID
	RunID        *uuid.UUID
	Source       string
	Billable     bool
	Model        string
	InputTokens  int
	CachedTokens int
	OutputTokens int
	ResponseID   string
	OccurredAt   time.Time
}

// ChargeLLM rates and records one completed model call. Model calls are never
// stopped after they are sent: actual usage is charged even when it makes the
// balance negative, and the account is then frozen.
func (s *Service) ChargeLLM(ctx context.Context, in LLMChargeInput) (UsageEvent, error) {
	occurred := in.OccurredAt
	if occurred.IsZero() {
		occurred = s.now().UTC()
	}
	in.OccurredAt = occurred
	qty := map[string]int64{
		MeterInputTokens:  int64(in.InputTokens - in.CachedTokens),
		MeterCachedInput:  int64(in.CachedTokens),
		MeterOutputTokens: int64(in.OutputTokens),
	}
	for k, v := range qty {
		if v < 0 {
			qty[k] = 0
		}
	}
	dims := map[string]string{"model_id": in.Model}

	lines, total, quoteErr := s.quote(ctx, ProductLLM, qty, dims)
	if in.Billable && quoteErr != nil {
		return UsageEvent{}, quoteErr
	}
	if quoteErr != nil {
		lines, total = nil, 0
	}

	key := llmIdempotencyKey(in)
	ev := UsageEvent{
		ID:              id.New(),
		UserID:          in.UserID,
		AssistantID:     in.AssistantID,
		RunID:           in.RunID,
		SourceType:      "llm",
		SourceID:        in.ResponseID,
		ProductKey:      ProductLLM,
		Lines:           lines,
		ActualUSDMicros: total,
		Status:          UsagePlatform,
		OccurredAt:      occurred,
		IdempotencyKey:  key,
	}
	if p, err := s.pricer(ctx); err == nil {
		bookID := p.book.ID
		ev.PriceBookID = &bookID
	}

	if in.Billable {
		ev.Status = UsageCharged
		if total > 0 {
			res, err := s.repo.ApplyUsage(ctx, ApplyUsageInput{
				UserID:          in.UserID,
				ActualUSDMicros: total,
				AllowNegative:   true,
				Reason:          "llm " + in.Source,
				ReferenceType:   "llm",
				ReferenceID:     in.ResponseID,
				IdempotencyKey:  key,
			})
			if err != nil {
				return UsageEvent{}, err
			}
			ev.LedgerEntryID = res.EntryID
		}
	}

	if err := s.repo.InsertUsageEvent(ctx, ev); err != nil {
		return UsageEvent{}, err
	}
	return ev, nil
}

// SearchChargeInput is one web_search or web_extract call.
type SearchChargeInput struct {
	UserID         uuid.UUID
	AssistantID    *uuid.UUID
	RunID          *uuid.UUID
	ToolCallID     *uuid.UUID
	Operation      string
	Quantity       int64
	Billable       bool
	IdempotencyKey string
	OccurredAt     time.Time
}

// ChargeSearch rates and records a search tool call.
func (s *Service) ChargeSearch(ctx context.Context, in SearchChargeInput) (UsageEvent, error) {
	if in.Quantity <= 0 {
		in.Quantity = 1
	}
	occurred := in.OccurredAt
	if occurred.IsZero() {
		occurred = s.now().UTC()
	}
	dims := map[string]string{"operation": in.Operation}
	qty := map[string]int64{MeterCalls: in.Quantity}
	lines, total, quoteErr := s.quote(ctx, ProductSearch, qty, dims)
	if in.Billable && quoteErr != nil {
		return UsageEvent{}, quoteErr
	}
	if quoteErr != nil {
		lines, total = nil, 0
	}
	key := in.IdempotencyKey
	if key == "" {
		key = fmt.Sprintf("search:%s:%d", in.UserID, occurred.UnixNano())
	}
	ev := UsageEvent{
		ID:              id.New(),
		UserID:          in.UserID,
		AssistantID:     in.AssistantID,
		RunID:           in.RunID,
		ToolCallID:      in.ToolCallID,
		SourceType:      "tool",
		SourceID:        key,
		ProductKey:      ProductSearch,
		Lines:           lines,
		ActualUSDMicros: total,
		Status:          UsagePlatform,
		OccurredAt:      occurred,
		IdempotencyKey:  key,
	}
	if p, err := s.pricer(ctx); err == nil {
		bookID := p.book.ID
		ev.PriceBookID = &bookID
	}
	if in.Billable {
		ev.Status = UsageCharged
		if total > 0 {
			res, err := s.repo.ApplyUsage(ctx, ApplyUsageInput{
				UserID:          in.UserID,
				ActualUSDMicros: total,
				AllowNegative:   true,
				Reason:          "search " + in.Operation,
				ReferenceType:   "search",
				ReferenceID:     key,
				IdempotencyKey:  key,
			})
			if err != nil {
				return UsageEvent{}, err
			}
			ev.LedgerEntryID = res.EntryID
		}
	}
	if err := s.repo.InsertUsageEvent(ctx, ev); err != nil {
		return UsageEvent{}, err
	}
	return ev, nil
}

// SandboxChargeInput is one billed sandbox interval.
type SandboxChargeInput struct {
	UserID         uuid.UUID
	AssistantID    *uuid.UUID
	SegmentID      uuid.UUID
	TemplateID     string
	Seconds        int64
	IdempotencyKey string
	OccurredAt     time.Time
}

// ChargeSandbox charges elapsed running seconds. Sandbox usage never overdraws:
// the repository charges at most the current balance and reports unbilled credits.
func (s *Service) ChargeSandbox(ctx context.Context, in SandboxChargeInput) (UsageEvent, error) {
	if in.Seconds <= 0 {
		return UsageEvent{}, nil
	}
	occurred := in.OccurredAt
	if occurred.IsZero() {
		occurred = s.now().UTC()
	}
	dims := map[string]string{"template_id": in.TemplateID}
	qty := map[string]int64{MeterSeconds: in.Seconds}
	lines, total, err := s.quote(ctx, ProductSandbox, qty, dims)
	if err != nil {
		return UsageEvent{}, err
	}
	key := in.IdempotencyKey
	if key == "" {
		key = fmt.Sprintf("sandbox:%s:%d", in.SegmentID, occurred.UnixNano())
	}
	res, err := s.repo.ApplyUsage(ctx, ApplyUsageInput{
		UserID:          in.UserID,
		ActualUSDMicros: total,
		AllowNegative:   false,
		Reason:          "sandbox runtime",
		ReferenceType:   "sandbox_segment",
		ReferenceID:     in.SegmentID.String(),
		IdempotencyKey:  key,
	})
	if err != nil {
		return UsageEvent{}, err
	}
	ev := UsageEvent{
		ID:                id.New(),
		UserID:            in.UserID,
		AssistantID:       in.AssistantID,
		SourceType:        "sandbox",
		SourceID:          in.SegmentID.String(),
		ProductKey:        ProductSandbox,
		Lines:             lines,
		ActualUSDMicros:   total,
		UnbilledUSDMicros: res.UnbilledUSDMicros,
		Status:            UsageCharged,
		OccurredAt:        occurred,
		LedgerEntryID:     res.EntryID,
		IdempotencyKey:    key,
	}
	if p, err := s.pricer(ctx); err == nil {
		bookID := p.book.ID
		ev.PriceBookID = &bookID
	}
	if err := s.repo.InsertUsageEvent(ctx, ev); err != nil {
		return UsageEvent{}, err
	}
	return ev, nil
}

// PriceBook management.

func (s *Service) ActivePriceBook(ctx context.Context) (PriceBook, []Price, error) {
	return s.repo.ActivePriceBook(ctx)
}

func (s *Service) ListPriceBooks(ctx context.Context) ([]PriceBook, error) {
	return s.repo.ListPriceBooks(ctx)
}

func (s *Service) GetPriceBook(ctx context.Context, id uuid.UUID) (PriceBook, []Price, error) {
	return s.repo.GetPriceBook(ctx, id)
}

func (s *Service) ListProducts(ctx context.Context) ([]ProductPolicy, error) {
	return s.repo.ListProducts(ctx)
}

func (s *Service) CreatePriceBook(ctx context.Context, in CreatePriceBookInput) (PriceBook, error) {
	if in.Version < 0 {
		return PriceBook{}, fmt.Errorf("price book version must be non-negative")
	}
	if len(in.Prices) == 0 {
		return PriceBook{}, fmt.Errorf("price book must contain at least one price")
	}
	for _, p := range in.Prices {
		if p.UnitSize <= 0 {
			return PriceBook{}, fmt.Errorf("price %s/%s unit_size must be positive", p.ProductKey, p.Meter)
		}
		if p.USDMicrosPerUnit < 0 {
			return PriceBook{}, fmt.Errorf("price %s/%s usd_micros_per_unit must be non-negative", p.ProductKey, p.Meter)
		}
	}
	return s.repo.CreatePriceBook(ctx, in)
}

func (s *Service) PublishPriceBook(ctx context.Context, id, actorID uuid.UUID) (PriceBook, error) {
	book, err := s.repo.PublishPriceBook(ctx, id, actorID)
	if err != nil {
		return PriceBook{}, err
	}
	s.invalidatePricer()
	return book, nil
}

func (s *Service) Hold(ctx context.Context, in HoldInput) error {
	return s.repo.Hold(ctx, in)
}

func (s *Service) ReleaseHold(ctx context.Context, holdID uuid.UUID, status string) error {
	return s.repo.ReleaseHold(ctx, holdID, status)
}

func (s *Service) ExpireHolds(ctx context.Context) (int, error) {
	return s.repo.ExpireHolds(ctx)
}

func (s *Service) OpenSandboxSegment(ctx context.Context, seg SandboxSegment) error {
	return s.repo.OpenSandboxSegment(ctx, seg)
}

func (s *Service) CloseSandboxSegment(ctx context.Context, sandboxID uuid.UUID, at time.Time) error {
	return s.repo.CloseSandboxSegment(ctx, sandboxID, at)
}

func (s *Service) ListOpenSandboxSegments(ctx context.Context, limit int) ([]SandboxSegment, error) {
	return s.repo.ListOpenSandboxSegments(ctx, limit)
}

// OpenSandboxUsage implements sandbox.UsageRecorder.
func (s *Service) OpenSandboxUsage(ctx context.Context, userID, assistantID, sandboxID uuid.UUID, templateID string, at time.Time) error {
	return s.repo.OpenSandboxSegment(ctx, SandboxSegment{
		ID:           id.New(),
		UserID:       userID,
		AssistantID:  assistantID,
		SandboxID:    sandboxID,
		TemplateID:   templateID,
		StartedAt:    at.UTC(),
		LastBilledAt: at.UTC(),
	})
}

// CloseSandboxUsage implements sandbox.UsageRecorder.
func (s *Service) CloseSandboxUsage(ctx context.Context, sandboxID uuid.UUID, at time.Time) error {
	return s.repo.CloseSandboxSegment(ctx, sandboxID, at.UTC())
}

// SweepSandbox bills open running-time segments and pauses sandboxes whose
// available credits have reached zero. The pause callback is supplied by the
// Temporal activity so core/credit does not depend on core/sandbox.
func (s *Service) SweepSandbox(ctx context.Context, limit int, pause func(context.Context, uuid.UUID, uuid.UUID) error) (int, int, error) {
	segments, err := s.repo.ListOpenSandboxSegments(ctx, limit)
	if err != nil {
		return 0, 0, err
	}
	billed, paused := 0, 0
	var failures []error
	for _, seg := range segments {
		now := s.now().UTC()
		elapsed := int64(now.Sub(seg.LastBilledAt).Seconds())
		if elapsed < 1 {
			continue
		}
		aid := seg.AssistantID
		ev, err := s.ChargeSandbox(ctx, SandboxChargeInput{
			UserID:         seg.UserID,
			AssistantID:    &aid,
			SegmentID:      seg.ID,
			TemplateID:     seg.TemplateID,
			Seconds:        elapsed,
			IdempotencyKey: fmt.Sprintf("sandbox:%s:%d", seg.ID, seg.LastBilledAt.Unix()),
			OccurredAt:     now,
		})
		if err != nil {
			failures = append(failures, fmt.Errorf("charge sandbox segment %s: %w", seg.ID, err))
			continue
		}
		if err := s.repo.MarkSandboxSegmentBilled(ctx, seg.ID, now, now); err != nil {
			failures = append(failures, fmt.Errorf("mark sandbox segment %s: %w", seg.ID, err))
			continue
		}
		billed++

		shouldPause := ev.UnbilledUSDMicros > 0
		if !shouldPause {
			if acct, err := s.Account(ctx, seg.UserID); err == nil && acct.AvailableUSDMicros <= 0 {
				shouldPause = true
			}
		}
		if shouldPause && pause != nil {
			if err := pause(ctx, seg.UserID, seg.AssistantID); err != nil {
				failures = append(failures, fmt.Errorf("pause sandbox %s: %w", seg.SandboxID, err))
				continue
			}
			_ = s.repo.CloseSandboxSegment(ctx, seg.SandboxID, now)
			paused++
		}
	}
	return billed, paused, errors.Join(failures...)
}

func (s *Service) MarkSandboxSegmentBilled(ctx context.Context, id uuid.UUID, lastBilledAt, at time.Time) error {
	return s.repo.MarkSandboxSegmentBilled(ctx, id, lastBilledAt, at)
}

// Pricing.

type pricer struct {
	book     PriceBook
	prices   []Price
	products map[string]ProductPolicy
}

func (s *Service) invalidatePricer() {
	s.mu.Lock()
	s.cached = nil
	s.cachedAt = time.Time{}
	s.mu.Unlock()
}

func (s *Service) pricer(ctx context.Context) (*pricer, error) {
	s.mu.RLock()
	if s.cached != nil && s.now().Sub(s.cachedAt) < s.ttl {
		cached := s.cached
		s.mu.RUnlock()
		return cached, nil
	}
	s.mu.RUnlock()

	book, prices, err := s.repo.ActivePriceBook(ctx)
	if err != nil {
		return nil, err
	}
	products, err := s.repo.ListProducts(ctx)
	if err != nil {
		return nil, err
	}
	p := &pricer{book: book, prices: prices, products: make(map[string]ProductPolicy, len(products))}
	for _, product := range products {
		p.products[product.ProductKey] = product
	}
	s.mu.Lock()
	s.cached = p
	s.cachedAt = s.now()
	s.mu.Unlock()
	return p, nil
}

func (s *Service) quote(ctx context.Context, product string, quantities map[string]int64, dims map[string]string) ([]UsageLine, int64, error) {
	p, err := s.pricer(ctx)
	if err != nil {
		return nil, 0, err
	}
	meters := make([]string, 0, len(quantities))
	for meter, qty := range quantities {
		if qty > 0 {
			meters = append(meters, meter)
		}
	}
	sort.Strings(meters)
	lines := make([]UsageLine, 0, len(meters))
	var total int64
	for _, meter := range meters {
		price, ok := p.find(product, meter, dims)
		if !ok {
			return nil, 0, fmt.Errorf("%w: %s/%s %v", ErrPriceMissing, product, meter, dims)
		}
		micros := rateUSDMicros(quantities[meter], price.USDMicrosPerUnit, price.UnitSize)
		if micros == 0 && price.USDMicrosPerUnit > 0 {
			micros = 1
		}
		total += micros
		lines = append(lines, UsageLine{
			Meter:            meter,
			Quantity:         quantities[meter],
			UnitSize:         price.UnitSize,
			USDMicrosPerUnit: price.USDMicrosPerUnit,
			USDMicros:        micros,
			Dimensions:       price.Dimensions,
		})
	}
	return lines, total, nil
}

func (p *pricer) find(product, meter string, dims map[string]string) (Price, bool) {
	var best Price
	bestScore := -1
	for _, price := range p.prices {
		if price.ProductKey != product || price.Meter != meter {
			continue
		}
		if !dimensionsMatch(price.Dimensions, dims) {
			continue
		}
		if len(price.Dimensions) > bestScore {
			best = price
			bestScore = len(price.Dimensions)
		}
	}
	return best, bestScore >= 0
}

func dimensionsMatch(price, actual map[string]string) bool {
	for k, v := range price {
		if actual[k] != v {
			return false
		}
	}
	return true
}

func rateUSDMicros(quantity, usdMicrosPerUnit, unitSize int64) int64 {
	if quantity <= 0 || usdMicrosPerUnit <= 0 || unitSize <= 0 {
		return 0
	}
	num := new(big.Int).Mul(big.NewInt(quantity), big.NewInt(usdMicrosPerUnit))
	num.Add(num, big.NewInt(unitSize-1))
	num.Div(num, big.NewInt(unitSize))
	if !num.IsInt64() {
		return maxInt64
	}
	return num.Int64()
}

func llmIdempotencyKey(in LLMChargeInput) string {
	if in.ResponseID != "" {
		return "llm:" + in.ResponseID
	}
	run := "none"
	if in.RunID != nil {
		run = in.RunID.String()
	}
	return fmt.Sprintf("llm:%s:%s:%d", in.Source, run, in.OccurredAt.UnixNano())
}
