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

func TestSessionAuthorizationUsesIsolatedUserAndAdminTables(t *testing.T) {
	dsn := os.Getenv("YUKI_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set YUKI_TEST_POSTGRES_URL to a disposable migrated database")
	}
	ctx := t.Context()
	db, err := postgres.Open(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(db.Close)

	userID, userSessionID := id.New(), id.New()
	_, err = db.Pool.Exec(ctx, "INSERT INTO users (id, email, username, password_hash) VALUES ($1, $2, $2, 'test')", userID, userID.String())
	require.NoError(t, err)
	repo := postgres.NewAccountRepository(db)
	require.NoError(t, repo.CreateSession(ctx, account.Session{
		ID: userSessionID, UserID: userID, DeviceID: "test", Platform: "web",
		RefreshTokenHash: userSessionID.String(), ExpiresAt: time.Now().Add(time.Hour),
	}))
	svc := account.NewService(repo, nil, account.Config{})
	claims, err := svc.ValidateSession(ctx, userID, userSessionID)
	require.NoError(t, err)
	require.Equal(t, account.PrincipalUser, claims.Principal)

	_, err = svc.ValidateAdminSession(ctx, userID, userSessionID)
	require.ErrorIs(t, err, domain.ErrUnauthorized)

	adminID, adminSessionID := id.New(), id.New()
	_, err = db.Pool.Exec(ctx, "INSERT INTO admins (id, email, username, password_hash, role) VALUES ($1, $2, $2, 'test', 'super_admin')", adminID, adminID.String())
	require.NoError(t, err)
	require.NoError(t, repo.CreateAdminSession(ctx, account.AdminSession{
		ID: adminSessionID, AdminID: adminID, DeviceID: "admin-web",
		RefreshTokenHash: adminSessionID.String(), ExpiresAt: time.Now().Add(time.Hour),
	}))
	adminClaims, err := svc.ValidateAdminSession(ctx, adminID, adminSessionID)
	require.NoError(t, err)
	require.Equal(t, account.PrincipalAdmin, adminClaims.Principal)
	require.Equal(t, account.RoleSuperAdmin, adminClaims.Role)

	require.NoError(t, svc.AdminLogout(ctx, adminSessionID, adminID))
	_, err = svc.ValidateAdminSession(ctx, adminID, adminSessionID)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
}
