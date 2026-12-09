package crypto_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/pkg/crypto"
)

func TestTOTPGenerateAndVerify(t *testing.T) {
	secret, err := crypto.GenerateTOTPSecret()
	require.NoError(t, err)
	require.Len(t, secret, 32)

	uri := crypto.BuildTOTPURI("Yuki", "alice@example.com", secret)
	require.Contains(t, uri, "otpauth://totp/")
	require.Contains(t, uri, "secret="+secret)
	require.Contains(t, uri, "issuer=Yuki")

	now := time.Unix(1700000000, 0).UTC()
	code, err := crypto.GenerateTOTP(secret, now)
	require.NoError(t, err)
	require.Len(t, code, 6)

	require.True(t, crypto.VerifyTOTP(secret, code, now, 1))
	require.True(t, crypto.VerifyTOTP(secret, code, now.Add(30*time.Second), 1))
	require.False(t, crypto.VerifyTOTP(secret, code, now.Add(90*time.Second), 1))
	require.False(t, crypto.VerifyTOTP(secret, "000000", now, 0))
}

func TestGenerateRecoveryCodes(t *testing.T) {
	plain, hashes, err := crypto.GenerateRecoveryCodes(8)
	require.NoError(t, err)
	require.Len(t, plain, 8)
	require.Len(t, hashes, 8)
	for i := range plain {
		require.Len(t, plain[i], 11) // XXXXX-XXXXX
		require.Equal(t, hashes[i], crypto.SHA256Hex([]byte(crypto.NormalizeRecoveryCode(plain[i]))))
	}
}
