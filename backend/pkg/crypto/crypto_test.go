package crypto_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/pkg/crypto"
)

func TestPasswordHashAndVerify(t *testing.T) {
	hash, err := crypto.HashPassword("super-secret-pass")
	require.NoError(t, err)
	require.Contains(t, hash, "$argon2id$")

	ok, err := crypto.VerifyPassword("super-secret-pass", hash)
	require.NoError(t, err)
	require.True(t, ok)

	ok, err = crypto.VerifyPassword("wrong-pass", hash)
	require.NoError(t, err)
	require.False(t, ok)
}

func TestAESGCMRoundTrip(t *testing.T) {
	key := crypto.DeriveKey32("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	ct, err := crypto.EncryptAESGCM(key, []byte(`{"Authorization":"Bearer secret"}`))
	require.NoError(t, err)

	pt, err := crypto.DecryptAESGCM(key, ct)
	require.NoError(t, err)
	require.Equal(t, `{"Authorization":"Bearer secret"}`, string(pt))
}
