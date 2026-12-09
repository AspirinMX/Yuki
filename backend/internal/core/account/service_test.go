package account_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/crypto"
)

type memAccountRepo struct {
	mu            sync.Mutex
	users         map[uuid.UUID]account.User
	sessions      map[uuid.UUID]account.Session
	admins        map[uuid.UUID]account.Admin
	adminSessions map[uuid.UUID]account.AdminSession
	settings      map[string]json.RawMessage
	localKeys     map[uuid.UUID][]byte
	verifTokens   map[string]account.VerificationToken
	oauthIdents   map[string]account.OAuthIdentity
}

func newMemAccountRepo() *memAccountRepo {
	return &memAccountRepo{
		users:         make(map[uuid.UUID]account.User),
		sessions:      make(map[uuid.UUID]account.Session),
		admins:        make(map[uuid.UUID]account.Admin),
		adminSessions: make(map[uuid.UUID]account.AdminSession),
		settings:      make(map[string]json.RawMessage),
		localKeys:     make(map[uuid.UUID][]byte),
		verifTokens:   make(map[string]account.VerificationToken),
		oauthIdents:   make(map[string]account.OAuthIdentity),
	}
}

func (m *memAccountRepo) CreateUser(ctx context.Context, user account.User) (account.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.users {
		if existing.Email == user.Email || existing.Username == user.Username {
			return account.User{}, domain.ErrConflict
		}
	}
	m.users[user.ID] = user
	return user, nil
}

func (m *memAccountRepo) GetUserByID(ctx context.Context, uid uuid.UUID) (account.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[uid]
	if !ok {
		return account.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *memAccountRepo) GetUserByEmailOrUsername(ctx context.Context, identifier string) (account.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if u.Email == identifier || u.Username == identifier {
			return u, nil
		}
	}
	return account.User{}, domain.ErrNotFound
}

func (m *memAccountRepo) UpdateUserProfile(ctx context.Context, userID uuid.UUID, displayName *string, avatarAssetID *uuid.UUID, settings *account.UserSettings) (account.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return account.User{}, domain.ErrNotFound
	}
	if displayName != nil {
		u.DisplayName = *displayName
	}
	if avatarAssetID != nil {
		u.AvatarAssetID = avatarAssetID
	}
	if settings != nil {
		u.Settings = *settings
	}
	m.users[userID] = u
	return u, nil
}

func (m *memAccountRepo) ListUsers(ctx context.Context, query string, limit, offset int) ([]account.User, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]account.User, 0, len(m.users))
	for _, u := range m.users {
		out = append(out, u)
	}
	return out, len(out), nil
}

func (m *memAccountRepo) AdminUpdateUserStatus(ctx context.Context, userID uuid.UUID, status string) (account.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return account.User{}, domain.ErrNotFound
	}
	u.Status = status
	m.users[userID] = u
	return u, nil
}

func (m *memAccountRepo) CreateSession(ctx context.Context, sess account.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[sess.ID] = sess
	return nil
}

func (m *memAccountRepo) GetSessionUserState(_ context.Context, userID, sessionID uuid.UUID) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	u, userExists := m.users[userID]
	if !ok || !userExists || s.UserID != userID || s.RevokedAt != nil || !s.ExpiresAt.After(time.Now()) {
		return "", domain.ErrUnauthorized
	}
	return u.Status, nil
}

func (m *memAccountRepo) GetSessionByRefreshHash(ctx context.Context, hash string) (account.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.RefreshTokenHash == hash {
			return s, nil
		}
	}
	return account.Session{}, domain.ErrNotFound
}

func (m *memAccountRepo) RotateSessionRefresh(ctx context.Context, sessionID uuid.UUID, oldHash, newHash string, newExpiresAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	if !ok || s.RefreshTokenHash != oldHash {
		return domain.ErrUnauthorized
	}
	s.RefreshTokenHash = newHash
	s.ExpiresAt = newExpiresAt
	m.sessions[sessionID] = s
	return nil
}

func (m *memAccountRepo) RevokeSession(ctx context.Context, sessionID, userID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	if ok && s.UserID == userID {
		now := time.Now().UTC()
		s.RevokedAt = &now
		m.sessions[sessionID] = s
	}
	return nil
}

func (m *memAccountRepo) UpsertDevicePushToken(ctx context.Context, userID uuid.UUID, deviceID, pushToken string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for sid, s := range m.sessions {
		if s.UserID == userID && s.DeviceID == deviceID {
			s.PushToken = pushToken
			m.sessions[sid] = s
		}
	}
	return nil
}

func (m *memAccountRepo) ListActivePushTokens(ctx context.Context, userID uuid.UUID) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var tokens []string
	for _, s := range m.sessions {
		if s.UserID == userID && s.RevokedAt == nil && s.PushToken != "" {
			tokens = append(tokens, s.PushToken)
		}
	}
	return tokens, nil
}

func (m *memAccountRepo) ListSettings(ctx context.Context) (map[string]json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make(map[string]json.RawMessage, len(m.settings))
	for k, v := range m.settings {
		cp[k] = v
	}
	return cp, nil
}

func (m *memAccountRepo) UpsertSettings(ctx context.Context, updates map[string]json.RawMessage, updatedBy uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range updates {
		m.settings[k] = v
	}
	return nil
}

func (m *memAccountRepo) GetOrInitLocalDBKey(ctx context.Context, userID uuid.UUID, candidateEnc []byte) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.users[userID]; !ok {
		return nil, domain.ErrNotFound
	}
	if existing, ok := m.localKeys[userID]; ok && len(existing) > 0 {
		cp := make([]byte, len(existing))
		copy(cp, existing)
		return cp, nil
	}
	cp := make([]byte, len(candidateEnc))
	copy(cp, candidateEnc)
	m.localKeys[userID] = cp
	return cp, nil
}

func (m *memAccountRepo) CreateAdmin(_ context.Context, admin account.Admin) (account.Admin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.admins {
		if existing.Email == admin.Email || existing.Username == admin.Username {
			return account.Admin{}, domain.ErrConflict
		}
	}
	m.admins[admin.ID] = admin
	return admin, nil
}

func (m *memAccountRepo) GetAdminByID(_ context.Context, aid uuid.UUID) (account.Admin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.admins[aid]
	if !ok {
		return account.Admin{}, domain.ErrNotFound
	}
	return a, nil
}

func (m *memAccountRepo) GetAdminByEmailOrUsername(_ context.Context, identifier string) (account.Admin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.admins {
		if a.Email == identifier || a.Username == identifier {
			return a, nil
		}
	}
	return account.Admin{}, domain.ErrNotFound
}

func (m *memAccountRepo) ListAdmins(_ context.Context, _ string, _, _ int) ([]account.Admin, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]account.Admin, 0, len(m.admins))
	for _, a := range m.admins {
		out = append(out, a)
	}
	return out, len(out), nil
}

func (m *memAccountRepo) UpdateAdmin(_ context.Context, adminID uuid.UUID, displayName, role, status *string) (account.Admin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.admins[adminID]
	if !ok {
		return account.Admin{}, domain.ErrNotFound
	}
	if displayName != nil {
		a.DisplayName = *displayName
	}
	if role != nil {
		a.Role = *role
	}
	if status != nil {
		a.Status = *status
	}
	m.admins[adminID] = a
	return a, nil
}

func (m *memAccountRepo) CreateAdminSession(_ context.Context, sess account.AdminSession) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.adminSessions[sess.ID] = sess
	return nil
}

func (m *memAccountRepo) GetAdminSessionState(_ context.Context, adminID, sessionID uuid.UUID) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.adminSessions[sessionID]
	a, exists := m.admins[adminID]
	if !ok || !exists || s.AdminID != adminID || s.RevokedAt != nil || !s.ExpiresAt.After(time.Now()) {
		return "", "", domain.ErrUnauthorized
	}
	return a.Role, a.Status, nil
}

func (m *memAccountRepo) GetAdminSessionByRefreshHash(_ context.Context, hash string) (account.AdminSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.adminSessions {
		if s.RefreshTokenHash == hash {
			return s, nil
		}
	}
	return account.AdminSession{}, domain.ErrNotFound
}

func (m *memAccountRepo) RotateAdminSessionRefresh(_ context.Context, sessionID uuid.UUID, oldHash, newHash string, newExpiresAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.adminSessions[sessionID]
	if !ok || s.RefreshTokenHash != oldHash {
		return domain.ErrUnauthorized
	}
	s.RefreshTokenHash = newHash
	s.ExpiresAt = newExpiresAt
	m.adminSessions[sessionID] = s
	return nil
}

func (m *memAccountRepo) RevokeAdminSession(_ context.Context, sessionID, adminID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.adminSessions[sessionID]
	if ok && s.AdminID == adminID {
		now := time.Now().UTC()
		s.RevokedAt = &now
		m.adminSessions[sessionID] = s
	}
	return nil
}

func (m *memAccountRepo) UpdateUserPassword(_ context.Context, userID uuid.UUID, passwordHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return domain.ErrNotFound
	}
	u.PasswordHash = passwordHash
	u.HasPassword = passwordHash != ""
	m.users[userID] = u
	return nil
}

func (m *memAccountRepo) MarkUserEmailVerified(_ context.Context, userID uuid.UUID, verifiedAt time.Time) (account.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return account.User{}, domain.ErrNotFound
	}
	u.EmailVerified = true
	u.EmailVerifiedAt = &verifiedAt
	m.users[userID] = u
	return u, nil
}

func (m *memAccountRepo) UpdateUserTOTP(_ context.Context, userID uuid.UUID, secretEnc []byte, enabled bool, recoveryHashes []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return domain.ErrNotFound
	}
	u.TOTPSecretEnc = secretEnc
	u.TOTPEnabled = enabled
	u.RecoveryHashes = recoveryHashes
	m.users[userID] = u
	return nil
}

func (m *memAccountRepo) SoftDeleteUser(_ context.Context, userID uuid.UUID, anonymizedEmail, anonymizedUsername string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return domain.ErrNotFound
	}
	u.Email = anonymizedEmail
	u.Username = anonymizedUsername
	u.PasswordHash = ""
	u.HasPassword = false
	u.Status = account.StatusDeleted
	m.users[userID] = u
	for k, ident := range m.oauthIdents {
		if ident.UserID == userID {
			delete(m.oauthIdents, k)
		}
	}
	return nil
}

func (m *memAccountRepo) CreateVerificationToken(_ context.Context, tok account.VerificationToken) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.verifTokens[tok.TokenHash] = tok
	return nil
}

func (m *memAccountRepo) ConsumeVerificationToken(_ context.Context, userID uuid.UUID, purpose, tokenHash string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	tok, ok := m.verifTokens[tokenHash]
	if !ok || tok.UserID != userID || tok.Purpose != purpose || tok.UsedAt != nil || !tok.ExpiresAt.After(now) {
		return domain.ErrNotFound
	}
	tok.UsedAt = &now
	m.verifTokens[tokenHash] = tok
	return nil
}

func (m *memAccountRepo) GetUserByOAuth(_ context.Context, provider, providerUserID string) (account.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ident, ok := m.oauthIdents[provider+":"+providerUserID]
	if !ok {
		return account.User{}, domain.ErrNotFound
	}
	u, ok := m.users[ident.UserID]
	if !ok {
		return account.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *memAccountRepo) UpsertOAuthIdentity(_ context.Context, identity account.OAuthIdentity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.oauthIdents[identity.Provider+":"+identity.ProviderUserID] = identity
	return nil
}

func (m *memAccountRepo) ListOAuthIdentities(_ context.Context, userID uuid.UUID) ([]account.OAuthIdentity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []account.OAuthIdentity
	for _, ident := range m.oauthIdents {
		if ident.UserID == userID {
			out = append(out, ident)
		}
	}
	return out, nil
}

func (m *memAccountRepo) DeleteOAuthIdentity(_ context.Context, userID uuid.UUID, provider string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, ident := range m.oauthIdents {
		if ident.UserID == userID && ident.Provider == provider {
			delete(m.oauthIdents, k)
			return nil
		}
	}
	return domain.ErrNotFound
}

func (m *memAccountRepo) ListActiveUserSessions(_ context.Context, userID uuid.UUID) ([]account.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []account.Session
	now := time.Now().UTC()
	for _, s := range m.sessions {
		if s.UserID == userID && s.RevokedAt == nil && s.ExpiresAt.After(now) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memAccountRepo) RevokeAllUserSessions(_ context.Context, userID uuid.UUID, exceptSessionID *uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for sid, s := range m.sessions {
		if s.UserID == userID && s.RevokedAt == nil {
			if exceptSessionID != nil && sid == *exceptSessionID {
				continue
			}
			s.RevokedAt = &now
			m.sessions[sid] = s
		}
	}
	return nil
}

func (m *memAccountRepo) UpdateAdminPassword(_ context.Context, adminID uuid.UUID, passwordHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.admins[adminID]
	if !ok {
		return domain.ErrNotFound
	}
	a.PasswordHash = passwordHash
	m.admins[adminID] = a
	return nil
}

func (m *memAccountRepo) UpdateAdminTOTP(_ context.Context, adminID uuid.UUID, secretEnc []byte, enabled bool, recoveryHashes []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.admins[adminID]
	if !ok {
		return domain.ErrNotFound
	}
	a.TOTPSecretEnc = secretEnc
	a.TOTPEnabled = enabled
	a.RecoveryHashes = recoveryHashes
	m.admins[adminID] = a
	return nil
}

func (m *memAccountRepo) ListActiveAdminSessions(_ context.Context, adminID uuid.UUID) ([]account.AdminSession, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []account.AdminSession
	now := time.Now().UTC()
	for _, s := range m.adminSessions {
		if s.AdminID == adminID && s.RevokedAt == nil && s.ExpiresAt.After(now) {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *memAccountRepo) RevokeAllAdminSessions(_ context.Context, adminID uuid.UUID, exceptSessionID *uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC()
	for sid, s := range m.adminSessions {
		if s.AdminID == adminID && s.RevokedAt == nil {
			if exceptSessionID != nil && sid == *exceptSessionID {
				continue
			}
			s.RevokedAt = &now
			m.adminSessions[sid] = s
		}
	}
	return nil
}

type memTickets struct {
	mu      sync.Mutex
	tickets map[string]account.AuthClaims
}

func (t *memTickets) SaveWSTicket(ctx context.Context, ticket string, session account.AuthClaims, ttl time.Duration) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tickets == nil {
		t.tickets = make(map[string]account.AuthClaims)
	}
	t.tickets[ticket] = session
	return nil
}

func (t *memTickets) ConsumeWSTicket(ctx context.Context, ticket string) (account.AuthClaims, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	uid, ok := t.tickets[ticket]
	if !ok {
		return account.AuthClaims{}, domain.ErrUnauthorized
	}
	delete(t.tickets, ticket)
	return uid, nil
}

func TestRegistrationAndAuthLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := newMemAccountRepo()
	tickets := &memTickets{}
	svc := account.NewService(repo, tickets, account.Config{
		JWTSecret: "test-jwt-secret-must-be-long-enough",
	})

	tokens, err := svc.Register(ctx, account.RegisterInput{
		Email:    "alice@example.com",
		Username: "alice",
		Password: "secret123",
		Platform: "ios",
	})
	require.NoError(t, err)
	require.NotEmpty(t, tokens.AccessToken)
	require.NotEmpty(t, tokens.RefreshToken)
	require.Equal(t, "alice", tokens.User.Username)

	// Open registration still enforces unique email and username.
	_, err = svc.Register(ctx, account.RegisterInput{
		Email:    "alice@example.com",
		Username: "alice2",
		Password: "secret123",
	})
	require.ErrorIs(t, err, domain.ErrConflict)

	// Validate access token & rotate refresh token.
	claims, err := svc.ParseAccessToken(ctx, tokens.AccessToken)
	require.NoError(t, err)
	require.Equal(t, tokens.User.ID, claims.UserID)

	refreshed, err := svc.Refresh(ctx, tokens.RefreshToken)
	require.NoError(t, err)
	require.NotEqual(t, tokens.RefreshToken, refreshed.RefreshToken)

	// Reusing old refresh token must fail.
	_, err = svc.Refresh(ctx, tokens.RefreshToken)
	require.ErrorIs(t, err, domain.ErrUnauthorized)

	// One-time WS ticket can only be consumed once.
	wsTicket, _, err := svc.IssueWSTicket(ctx, claims)
	require.NoError(t, err)
	session, err := svc.ConsumeWSTicket(ctx, wsTicket)
	require.NoError(t, err)
	require.Equal(t, claims, session)
	_, err = svc.ConsumeWSTicket(ctx, wsTicket)
	require.ErrorIs(t, err, domain.ErrUnauthorized)

	wsTicket, _, err = svc.IssueWSTicket(ctx, claims)
	require.NoError(t, err)
	_, err = svc.AdminUpdateUserStatus(ctx, claims.UserID, account.StatusSuspended)
	require.NoError(t, err)
	_, err = svc.ParseAccessToken(ctx, refreshed.AccessToken)
	require.ErrorIs(t, err, domain.ErrUserSuspended)
	_, err = svc.ConsumeWSTicket(ctx, wsTicket)
	require.ErrorIs(t, err, domain.ErrUserSuspended)

	_, err = svc.AdminUpdateUserStatus(ctx, claims.UserID, account.StatusActive)
	require.NoError(t, err)
	wsTicket, _, err = svc.IssueWSTicket(ctx, claims)
	require.NoError(t, err)
	require.NoError(t, svc.Logout(ctx, claims.SessionID, claims.UserID))
	_, err = svc.ParseAccessToken(ctx, refreshed.AccessToken)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
	_, err = svc.ConsumeWSTicket(ctx, wsTicket)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
}

func TestAdminAndUserAccountsAreIsolated(t *testing.T) {
	ctx := context.Background()
	repo := newMemAccountRepo()
	svc := account.NewService(repo, &memTickets{}, account.Config{
		JWTSecret: "test-jwt-secret-must-be-long-enough",
	})

	userTokens, err := svc.Register(ctx, account.RegisterInput{
		Email: "user@example.com", Username: "enduser", Password: "secret123", Platform: "android",
	})
	require.NoError(t, err)

	adminRec, err := svc.CreateAdmin(ctx, account.CreateAdminInput{
		Email: "admin@example.com", Username: "rootadmin", Password: "adminpassword123", Role: account.RoleSuperAdmin,
	})
	require.NoError(t, err)
	require.Equal(t, account.RoleSuperAdmin, adminRec.Role)

	adminTokens, err := svc.AdminLogin(ctx, account.AdminLoginInput{
		Identifier: "rootadmin", Password: "adminpassword123",
	})
	require.NoError(t, err)
	require.Equal(t, adminRec.ID, adminTokens.Admin.ID)

	// Cross-principal token isolation: user token fails ParseAdminAccessToken, admin token fails ParseAccessToken.
	_, err = svc.ParseAdminAccessToken(ctx, userTokens.AccessToken)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
	_, err = svc.ParseAccessToken(ctx, adminTokens.AccessToken)
	require.ErrorIs(t, err, domain.ErrUnauthorized)

	// Valid admin token resolves live role and rotates cleanly.
	adminClaims, err := svc.ParseAdminAccessToken(ctx, adminTokens.AccessToken)
	require.NoError(t, err)
	require.Equal(t, account.PrincipalAdmin, adminClaims.Principal)
	require.Equal(t, account.RoleSuperAdmin, adminClaims.Role)

	refreshed, err := svc.AdminRefresh(ctx, adminTokens.RefreshToken)
	require.NoError(t, err)
	require.NotEqual(t, adminTokens.RefreshToken, refreshed.RefreshToken)

	require.NoError(t, svc.AdminLogout(ctx, adminClaims.SessionID, adminClaims.UserID))
	_, err = svc.ParseAdminAccessToken(ctx, refreshed.AccessToken)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
}

func TestUpdateMeMergesUserSettingsAndNormalizesInterests(t *testing.T) {
	ctx := context.Background()
	repo := newMemAccountRepo()
	svc := account.NewService(repo, &memTickets{}, account.Config{
		JWTSecret: "test-jwt-secret-must-be-long-enough",
	})

	tokens, err := svc.Register(ctx, account.RegisterInput{
		Email:    "merge@example.com",
		Username: "mergeuser",
		Password: "secret123",
		Timezone: "Asia/Tokyo",
	})
	require.NoError(t, err)
	require.Equal(t, "Asia/Tokyo", tokens.User.Settings.Timezone)
	require.True(t, tokens.User.Settings.IsProactiveEnabled())

	done := true
	updated, err := svc.UpdateMe(ctx, tokens.User.ID, nil, nil, &account.UserSettings{
		Interests:           []string{"tech_ai", "unknown_topic", "tech_ai", "finance"},
		OnboardingCompleted: &done,
	})
	require.NoError(t, err)
	require.Equal(t, "Asia/Tokyo", updated.Settings.Timezone)
	require.Equal(t, "zh-CN", updated.Settings.Locale)
	require.Equal(t, []string{"tech_ai", "finance"}, updated.Settings.Interests)
	require.NotNil(t, updated.Settings.OnboardingCompleted)
	require.True(t, *updated.Settings.OnboardingCompleted)

	// Partial update toggling proactive_enabled must preserve interests and timezone.
	disabled := false
	updated2, err := svc.UpdateMe(ctx, tokens.User.ID, nil, nil, &account.UserSettings{
		ProactiveEnabled: &disabled,
	})
	require.NoError(t, err)
	require.Equal(t, []string{"tech_ai", "finance"}, updated2.Settings.Interests)
	require.False(t, updated2.Settings.IsProactiveEnabled())
	require.Equal(t, "Asia/Tokyo", updated2.Settings.Timezone)

	// Passing an explicit empty slice clears interests cleanly while keeping other settings.
	updated3, err := svc.UpdateMe(ctx, tokens.User.ID, nil, nil, &account.UserSettings{
		Interests: []string{},
	})
	require.NoError(t, err)
	require.Empty(t, updated3.Settings.Interests)
	require.False(t, updated3.Settings.IsProactiveEnabled())
}

func TestLocalDBKeyLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := newMemAccountRepo()
	svc := account.NewService(repo, &memTickets{}, account.Config{
		JWTSecret:     "test-jwt-secret-must-be-long-enough",
		EncryptionKey: "test-master-encryption-key-32-bytes!",
	})

	alice, err := svc.Register(ctx, account.RegisterInput{
		Email:    "alice-db@example.com",
		Username: "alicedb",
		Password: "secret123",
		Platform: "android",
	})
	require.NoError(t, err)
	require.Len(t, alice.LocalDBKey, 64)

	// Re-login and token refresh must return the exact same per-user local DB key.
	loggedIn, err := svc.Login(ctx, account.LoginInput{
		Identifier: "alicedb",
		Password:   "secret123",
		Platform:   "ios",
	})
	require.NoError(t, err)
	require.Equal(t, alice.LocalDBKey, loggedIn.LocalDBKey)

	refreshed, err := svc.Refresh(ctx, loggedIn.RefreshToken)
	require.NoError(t, err)
	require.Equal(t, alice.LocalDBKey, refreshed.LocalDBKey)

	ensured, err := svc.EnsureLocalDBKey(ctx, alice.User.ID)
	require.NoError(t, err)
	require.Equal(t, alice.LocalDBKey, ensured)

	// Different users must receive distinct random local DB keys.
	bob, err := svc.Register(ctx, account.RegisterInput{
		Email:    "bob-db@example.com",
		Username: "bobdb",
		Password: "secret123",
		Platform: "android",
	})
	require.NoError(t, err)
	require.Len(t, bob.LocalDBKey, 64)
	require.NotEqual(t, alice.LocalDBKey, bob.LocalDBKey)
}

type fakeMailer struct {
	mu          sync.Mutex
	verifyCodes map[string]string
	resetCodes  map[string]string
}

func (f *fakeMailer) SendVerificationEmail(_ context.Context, toEmail, _, code string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.verifyCodes == nil {
		f.verifyCodes = make(map[string]string)
	}
	f.verifyCodes[toEmail] = code
	return nil
}

func (f *fakeMailer) SendPasswordResetEmail(_ context.Context, toEmail, _, code string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.resetCodes == nil {
		f.resetCodes = make(map[string]string)
	}
	f.resetCodes[toEmail] = code
	return nil
}

type fakeOAuth struct {
	infos map[string]account.OAuthUserInfo
}

func (f *fakeOAuth) EnabledProviders() []string {
	return []string{account.OAuthProviderGitHub, account.OAuthProviderLinuxDo}
}

func (f *fakeOAuth) AuthorizeURL(provider, state string) (string, error) {
	return "https://oauth.example.test/" + provider + "?state=" + state, nil
}

func (f *fakeOAuth) ExchangeCode(_ context.Context, provider, code string) (account.OAuthUserInfo, error) {
	return f.infos[provider+":"+code], nil
}

func TestAccountSecurityTOTPOAuthEmailResetSessionsAndDelete(t *testing.T) {
	ctx := context.Background()
	repo := newMemAccountRepo()
	mailer := &fakeMailer{}
	oauth := &fakeOAuth{
		infos: map[string]account.OAuthUserInfo{
			"linuxdo:ld-code": {
				Provider:       account.OAuthProviderLinuxDo,
				ProviderUserID: "ld-42",
				Username:       "linuxdoer",
				DisplayName:    "LinuxDo User",
				Email:          "ld@example.com",
			},
		},
	}
	svc := account.NewService(repo, &memTickets{}, account.Config{
		JWTSecret:     "test-jwt-secret-must-be-long-enough",
		EncryptionKey: "test-encryption-key-must-be-32-bytes!",
		Mailer:        mailer,
		OAuth:         oauth,
	})

	// 1. Register + Email Verification
	tok1, err := svc.Register(ctx, account.RegisterInput{
		Email: "sec@example.com", Username: "secuser", Password: "password123", Platform: "android", DeviceID: "dev-1",
	})
	require.NoError(t, err)
	require.False(t, tok1.User.EmailVerified)
	verifyCode := mailer.verifyCodes["sec@example.com"]
	require.Len(t, verifyCode, 6)

	verifiedUser, err := svc.VerifyEmail(ctx, tok1.User.ID, verifyCode)
	require.NoError(t, err)
	require.True(t, verifiedUser.EmailVerified)

	// 2. Multi-device session listing + revoke others
	tok2, err := svc.Login(ctx, account.LoginInput{
		Identifier: "secuser", Password: "password123", Platform: "ios", DeviceID: "dev-2",
	})
	require.NoError(t, err)
	claims1, err := svc.ParseAccessToken(ctx, tok1.AccessToken)
	require.NoError(t, err)
	sessions, err := svc.ListUserSessions(ctx, tok1.User.ID, claims1.SessionID)
	require.NoError(t, err)
	require.Len(t, sessions, 2)
	require.NoError(t, svc.RevokeOtherUserSessions(ctx, tok1.User.ID, claims1.SessionID))
	_, err = svc.ParseAccessToken(ctx, tok2.AccessToken)
	require.ErrorIs(t, err, domain.ErrUnauthorized)

	// 3. TOTP 2FA setup, enable, MFA login challenge, recovery code, and disable
	setup, err := svc.SetupUserTOTP(ctx, tok1.User.ID)
	require.NoError(t, err)
	require.Contains(t, setup.OTPAuthURI, "otpauth://totp/")
	codeNow, err := crypto.GenerateTOTP(setup.Secret, time.Now().UTC())
	require.NoError(t, err)
	recoveryCodes, err := svc.EnableUserTOTP(ctx, tok1.User.ID, codeNow)
	require.NoError(t, err)
	require.Len(t, recoveryCodes, 8)

	challenge, err := svc.Login(ctx, account.LoginInput{
		Identifier: "secuser", Password: "password123", Platform: "web",
	})
	require.NoError(t, err)
	require.True(t, challenge.MFARequired)
	require.Empty(t, challenge.AccessToken)
	require.NotEmpty(t, challenge.MFAToken)

	mfaVerified, err := svc.VerifyUserMFALogin(ctx, challenge.MFAToken, recoveryCodes[0], "dev-3", "Browser", "web")
	require.NoError(t, err)
	require.NotEmpty(t, mfaVerified.AccessToken)

	// Used recovery code cannot be reused.
	_, err = svc.VerifyUserMFALogin(ctx, challenge.MFAToken, recoveryCodes[0], "dev-3", "Browser", "web")
	require.ErrorIs(t, err, domain.ErrUnauthorized)

	require.NoError(t, svc.DisableUserTOTP(ctx, tok1.User.ID, "password123", recoveryCodes[1]))

	// 4. Forgot + Reset Password revokes existing sessions
	require.NoError(t, svc.ForgotPassword(ctx, "sec@example.com"))
	resetCode := mailer.resetCodes["sec@example.com"]
	require.Len(t, resetCode, 6)
	require.NoError(t, svc.ResetPassword(ctx, "sec@example.com", resetCode, "newpass456"))
	_, err = svc.ParseAccessToken(ctx, tok1.AccessToken)
	require.ErrorIs(t, err, domain.ErrUnauthorized)

	// 5. LinuxDo OAuth2 login creates verified user & guards against unlinking sole login method
	authURL, err := svc.StartOAuth(account.OAuthProviderLinuxDo, "yuki://auth/oauth-callback", "login", nil)
	require.NoError(t, err)
	stateIdx := len("https://oauth.example.test/linuxdo?state=")
	state := authURL[stateIdx:]
	cbRes, err := svc.HandleOAuthCallback(ctx, account.OAuthProviderLinuxDo, "ld-code", state)
	require.NoError(t, err)
	require.NotEmpty(t, cbRes.ExchangeCode)

	oauthTokens, err := svc.CompleteOAuthExchange(ctx, cbRes.ExchangeCode, "dev-oauth", "Phone", "android")
	require.NoError(t, err)
	require.Equal(t, "linuxdoer", oauthTokens.User.Username)
	require.True(t, oauthTokens.User.EmailVerified)
	err = svc.UnlinkUserOAuthIdentity(ctx, oauthTokens.User.ID, account.OAuthProviderLinuxDo)
	require.Error(t, err) // cannot unlink sole login method without password

	// 6. Account deletion requires DELETE confirmation + password and revokes sessions
	relogged, err := svc.Login(ctx, account.LoginInput{Identifier: "secuser", Password: "newpass456"})
	require.NoError(t, err)
	require.NoError(t, svc.DeleteUserAccount(ctx, relogged.User.ID, "newpass456", "", "DELETE"))
	_, err = svc.ParseAccessToken(ctx, relogged.AccessToken)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
}
