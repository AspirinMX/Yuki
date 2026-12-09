package app_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/app"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

func TestLoadConfigDesktopMaxRuntime(t *testing.T) {
	t.Setenv("DESKTOP_MAX_RUNTIME", "20m")
	cfg, err := app.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, 20*time.Minute, cfg.DesktopMaxRuntime)

	t.Setenv("DESKTOP_MAX_RUNTIME", "2h")
	_, err = app.LoadConfig()
	require.Error(t, err)
}

func TestLoadConfigDefaultsAndValidation(t *testing.T) {
	cfg, err := app.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, "gpt-6.2-astra", cfg.OpenAIDefaultModel)
	require.Equal(t, 1_000_000, cfg.OpenAIMaxInputTokens)
	require.Equal(t, 128_000, cfg.OpenAIMaxOutputTokens)
	require.InDelta(t, 0.80, cfg.OpenAICompactRatio, 1e-9)
	require.Equal(t, domain.ReasoningMedium, cfg.OpenAIReasoningEffort)
	require.Equal(t, "yuki-summary-queue", cfg.TemporalSummaryTaskQueue)
	require.Equal(t, "yuki_summary_chunks_v1", cfg.ESSummaryIndex)
	require.Equal(t, "yuki_context_items_v1", cfg.ESContextIndex)
	require.Equal(t, 2, cfg.SummaryWorkerConcurrency)
	require.Equal(t, 3, cfg.SummaryMaxAttempts)
	require.Equal(t, 500, cfg.AgentSoftStepWarn)
	require.Equal(t, 50, cfg.AgentHardStepGrace)
	require.Equal(t, "yuki-sandbox-base-v2", cfg.CubeSandboxTemplateID)
	require.Equal(t, 15*time.Minute, cfg.DesktopMaxRuntime)
	require.Empty(t, cfg.XrayAPIAddr)

	t.Setenv("OPENAI_REASONING_EFFORT", "invalid")
	_, err = app.LoadConfig()
	require.Error(t, err)
}
