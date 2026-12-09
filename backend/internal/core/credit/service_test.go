package credit

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestRateCreditsRoundsUpAndHandlesFreeMeters(t *testing.T) {
	require.Equal(t, int64(0), rateCredits(0, 100, 1_000_000))
	require.Equal(t, int64(0), rateCredits(10, 0, 1_000_000))
	require.Equal(t, int64(1), rateCredits(1, 100, 1_000_000))
	require.Equal(t, int64(100), rateCredits(1_000_000, 100, 1_000_000))
	require.Equal(t, int64(101), rateCredits(1_000_001, 100, 1_000_000))
	require.Equal(t, int64(3), rateCredits(61, 2, 60))
}

func TestPricerPrefersSpecificDimensions(t *testing.T) {
	bookID := uuid.New()
	p := &pricer{
		book: PriceBook{ID: bookID},
		prices: []Price{
			{ProductKey: ProductLLM, Meter: MeterInputTokens, Dimensions: map[string]string{}, UnitSize: 1_000_000, CreditsPerUnit: 100},
			{ProductKey: ProductLLM, Meter: MeterInputTokens, Dimensions: map[string]string{"model_id": "astra"}, UnitSize: 1_000_000, CreditsPerUnit: 300},
		},
	}
	got, ok := p.find(ProductLLM, MeterInputTokens, map[string]string{"model_id": "astra"})
	require.True(t, ok)
	require.Equal(t, int64(300), got.CreditsPerUnit)

	got, ok = p.find(ProductLLM, MeterInputTokens, map[string]string{"model_id": "other"})
	require.True(t, ok)
	require.Equal(t, int64(100), got.CreditsPerUnit)

	_, ok = p.find(ProductLLM, MeterOutputTokens, map[string]string{"model_id": "astra"})
	require.False(t, ok)
}

func TestAdminDeltaRejectsInvalidInputBeforeRepository(t *testing.T) {
	svc := NewService(nil)
	userID := uuid.New()

	_, err := svc.AdminDelta(context.Background(), ApplyDeltaInput{UserID: userID})
	require.ErrorIs(t, err, ErrInvalidDelta)

	_, err = svc.AdminDelta(context.Background(), ApplyDeltaInput{UserID: userID, Delta: 10})
	require.ErrorIs(t, err, ErrInvalidDelta)

	_, err = svc.AdminDelta(context.Background(), ApplyDeltaInput{
		UserID: userID, Delta: 10, Kind: KindGrant, Reason: "test",
	})
	require.ErrorIs(t, err, ErrInvalidDelta)
}
