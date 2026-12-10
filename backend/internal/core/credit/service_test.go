package credit

import (
	"context"
	"testing"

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
