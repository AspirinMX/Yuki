package credit

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestRateUSDMicrosRoundsUpAndHandlesFreeMeters(t *testing.T) {
	require.Equal(t, int64(0), rateUSDMicros(0, 1_000_000, 1_000_000))
	require.Equal(t, int64(0), rateUSDMicros(10, 0, 1_000_000))
	require.Equal(t, int64(1), rateUSDMicros(1, 100_000, 1_000_000))
	require.Equal(t, int64(1_000_000), rateUSDMicros(1_000_000, 1_000_000, 1_000_000))
	require.Equal(t, int64(1_000_001), rateUSDMicros(1_000_001, 1_000_000, 1_000_000))
	require.Equal(t, int64(2_034), rateUSDMicros(61, 2_000, 60))
}

func TestParseUSDToMicros(t *testing.T) {
	v, err := ParseUSDToMicros("10")
	require.NoError(t, err)
	require.Equal(t, int64(10_000_000), v)

	v, err = ParseUSDToMicros("0.25")
	require.NoError(t, err)
	require.Equal(t, int64(250_000), v)

	v, err = ParseUSDToMicros("-1.500001")
	require.NoError(t, err)
	require.Equal(t, int64(-1_500_001), v)

	v, err = ParseUSDToMicros("0.000001")
	require.NoError(t, err)
	require.Equal(t, int64(1), v)

	v, err = ParseUSDToMicros("0")
	require.NoError(t, err)
	require.Equal(t, int64(0), v)

	_, err = ParseUSDToMicros("0.0000001")
	require.Error(t, err)

	_, err = ParseUSDToMicros("abc")
	require.Error(t, err)
}

func TestPricerPrefersSpecificDimensions(t *testing.T) {
	bookID := uuid.New()
	p := &pricer{
		book: PriceBook{ID: bookID},
		prices: []Price{
			{ProductKey: ProductLLM, Meter: MeterInputTokens, Dimensions: map[string]string{}, UnitSize: 1_000_000, USDMicrosPerUnit: 1_000_000},
			{ProductKey: ProductLLM, Meter: MeterInputTokens, Dimensions: map[string]string{"model_id": "astra"}, UnitSize: 1_000_000, USDMicrosPerUnit: 3_000_000},
		},
	}
	got, ok := p.find(ProductLLM, MeterInputTokens, map[string]string{"model_id": "astra"})
	require.True(t, ok)
	require.Equal(t, int64(3_000_000), got.USDMicrosPerUnit)

	got, ok = p.find(ProductLLM, MeterInputTokens, map[string]string{"model_id": "other"})
	require.True(t, ok)
	require.Equal(t, int64(1_000_000), got.USDMicrosPerUnit)

	_, ok = p.find(ProductLLM, MeterOutputTokens, map[string]string{"model_id": "astra"})
	require.False(t, ok)
}

func TestAdminDeltaRejectsInvalidInputBeforeRepository(t *testing.T) {
	svc := NewService(nil)
	userID := uuid.New()

	_, err := svc.AdminDelta(context.Background(), ApplyDeltaInput{UserID: userID})
	require.ErrorIs(t, err, ErrInvalidDelta)

	_, err = svc.AdminDelta(context.Background(), ApplyDeltaInput{UserID: userID, DeltaUSDMicros: 10})
	require.ErrorIs(t, err, ErrInvalidDelta)

	_, err = svc.AdminDelta(context.Background(), ApplyDeltaInput{
		UserID: userID, DeltaUSDMicros: 10, Kind: KindGrant, Reason: "test",
	})
	require.ErrorIs(t, err, ErrInvalidDelta)
}

type fakeSummaryRepo struct {
	Repository
	acct       Account
	daily      []DailyUsageBucket
	gotFromUTC time.Time
	gotToUTC   time.Time
	gotTZ      int
}

func (f *fakeSummaryRepo) EnsureAccount(context.Context, uuid.UUID) error { return nil }
func (f *fakeSummaryRepo) GetAccount(context.Context, uuid.UUID) (Account, error) {
	return f.acct, nil
}
func (f *fakeSummaryRepo) ListDailyUsage(_ context.Context, _ uuid.UUID, fromUTC, toUTC time.Time, tz int) ([]DailyUsageBucket, error) {
	f.gotFromUTC = fromUTC
	f.gotToUTC = toUTC
	f.gotTZ = tz
	return f.daily, nil
}

func TestMonthlySummaryFillsCalendarDaysAndAggregatesTotals(t *testing.T) {
	userID := uuid.New()
	repo := &fakeSummaryRepo{
		acct: Account{UserID: userID, BalanceUSDMicros: 5_000_000, AvailableUSDMicros: 5_000_000, Status: StatusActive},
		daily: []DailyUsageBucket{
			{Date: "2026-02-03", SpendUSDMicros: 1200, InputTokens: 100, CachedInputTokens: 50, OutputTokens: 25, SandboxSeconds: 90},
			{Date: "2026-02-28", SpendUSDMicros: 3400, InputTokens: 300, OutputTokens: 100, SandboxSeconds: 30},
		},
	}
	svc := NewService(repo).WithClock(func() time.Time {
		return time.Date(2026, 2, 15, 12, 0, 0, 0, time.UTC)
	})

	sum, err := svc.MonthlySummary(context.Background(), userID, "2026-02", 480)
	require.NoError(t, err)
	require.Equal(t, "2026-02", sum.Month)
	require.Len(t, sum.Days, 28)
	require.Equal(t, 480, repo.gotTZ)
	// 2026-02-01 00:00:00+08:00 == 2026-01-31 16:00:00Z
	require.Equal(t, time.Date(2026, 1, 31, 16, 0, 0, 0, time.UTC), repo.gotFromUTC)
	require.Equal(t, time.Date(2026, 2, 28, 16, 0, 0, 0, time.UTC), repo.gotToUTC)
	require.Equal(t, int64(4600), sum.Totals.SpendUSDMicros)
	require.Equal(t, int64(575), sum.Totals.TotalTokens)
	require.Equal(t, int64(120), sum.Totals.SandboxSeconds)
	require.Equal(t, "2026-02-01", sum.Days[0].Date)
	require.Equal(t, int64(0), sum.Days[0].SpendUSDMicros)
	require.Equal(t, int64(175), sum.Days[2].TotalTokens)
	require.Equal(t, int64(400), sum.Days[27].TotalTokens)

	_, err = svc.MonthlySummary(context.Background(), userID, "bad-month", 0)
	require.ErrorIs(t, err, ErrInvalidDelta)
}
