package domain_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/domain"
)

func TestReasoningEffortEnum(t *testing.T) {
	for _, level := range []string{"none", "low", "medium", "high", "xhigh", "max"} {
		eff, err := domain.ParseReasoningEffort(level)
		require.NoError(t, err)
		require.Equal(t, domain.ReasoningEffort(level), eff)
	}
	for _, invalid := range []string{"", "minimal", "ultra", "HIGH"} {
		_, err := domain.ParseReasoningEffort(invalid)
		require.Error(t, err)
	}
}

func TestAstraModelLimitsAndCompactThreshold(t *testing.T) {
	require.Equal(t, 1_000_000, domain.AstraMaxInputTokens)
	require.Equal(t, 128_000, domain.AstraMaxOutputTokens)
	require.Equal(t, 800_000, domain.CompactThresholdTokens(domain.AstraMaxInputTokens, domain.DefaultCompactRatio))

	require.NoError(t, domain.ValidateModelLimits(1_000_000, 128_000, 0.80))
	require.Error(t, domain.ValidateModelLimits(1_100_000, 128_000, 0.80))
	require.Error(t, domain.ValidateModelLimits(1_000_000, 200_000, 0.80))
}
