package tokens_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/pkg/tokens"
)

func TestEstimateText(t *testing.T) {
	require.Equal(t, 0, tokens.EstimateText(""))
	require.Greater(t, tokens.EstimateText("hello world"), 0)
	require.Greater(t, tokens.EstimateText("你好世界，这是一个测试"), 10)
}
