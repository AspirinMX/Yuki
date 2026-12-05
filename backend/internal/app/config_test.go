package app_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/app"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

func TestLoadConfigDefaultsAndValidation(t *testing.T) {
	cfg, err := app.LoadConfig()
	require.NoError(t, err)
	require.Equal(t, "gpt-6.2-astra", cfg.OpenAIDefaultModel)
	require.Equal(t, 272_000, cfg.OpenAIMaxInputTokens)
	require.Equal(t, 128_000, cfg.OpenAIMaxOutputTokens)
	require.InDelta(t, 0.80, cfg.OpenAICompactRatio, 1e-9)
	require.Equal(t, domain.ReasoningMedium, cfg.OpenAIReasoningEffort)
	require.Equal(t, 500, cfg.AgentSoftStepWarn)
	require.Equal(t, 50, cfg.AgentHardStepGrace)
	require.Empty(t, cfg.SandboxEgressSocks5Addr)
	require.Equal(t, 1080, cfg.SandboxEgressSocks5Port)
	require.Equal(t, "udp", cfg.SandboxEgressSocks5UDPMode)
	require.Equal(t, "mapdns", cfg.SandboxEgressDNSMode)
	require.Empty(t, cfg.XrayAPIAddr)

	t.Setenv("SANDBOX_EGRESS_SOCKS5_ADDR", "not-an-ip")
	_, err = app.LoadConfig()
	require.Error(t, err)

	t.Setenv("SANDBOX_EGRESS_SOCKS5_ADDR", "198.18.0.5")
	_, err = app.LoadConfig()
	require.Error(t, err)

	t.Setenv("SANDBOX_EGRESS_SOCKS5_ADDR", "")
	t.Setenv("OPENAI_REASONING_EFFORT", "invalid")
	_, err = app.LoadConfig()
	require.Error(t, err)
}
