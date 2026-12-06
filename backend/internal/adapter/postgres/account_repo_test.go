package postgres_test

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/adapter/postgres"
	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

func TestSessionAuthorizationUsesCurrentAccountState(t *testing.T) {
	dsn := os.Getenv("YUKI_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set YUKI_TEST_POSTGRES_URL to a disposable migrated database")
	}
	ctx := t.Context()
	db, err := postgres.Open(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(db.Close)
	userID, sessionID := id.New(), id.New()
	_, err = db.Pool.Exec(ctx, "INSERT INTO users (id, email, username, password_hash, role) VALUES ($1, $2, $2, 'test', 'admin')", userID, userID.String())
	require.NoError(t, err)
	repo := postgres.NewAccountRepository(db)
	require.NoError(t, repo.CreateSession(ctx, account.Session{
		ID: sessionID, UserID: userID, DeviceID: "test", Platform: "web",
		RefreshTokenHash: sessionID.String(), ExpiresAt: time.Now().Add(time.Hour),
	}))
	svc := account.NewService(repo, nil, account.Config{})
	claims, err := svc.ValidateSession(ctx, userID, sessionID)
	require.NoError(t, err)
	require.Equal(t, account.RoleAdmin, claims.Role)
	role := account.RoleUser
	_, err = svc.AdminUpdateUser(ctx, userID, &role, nil)
	require.NoError(t, err)
	claims, err = svc.ValidateSession(ctx, userID, sessionID)
	require.NoError(t, err)
	require.Equal(t, account.RoleUser, claims.Role)
	_, err = svc.ValidateSession(ctx, id.New(), sessionID)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
	require.NoError(t, svc.Logout(ctx, sessionID, userID))
	_, err = svc.ValidateSession(ctx, userID, sessionID)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
}
