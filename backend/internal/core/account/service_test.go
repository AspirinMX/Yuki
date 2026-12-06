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
	"github.com/AspirinMX/yuki/pkg/id"
)

type memAccountRepo struct {
	mu       sync.Mutex
	users    map[uuid.UUID]account.User
	invites  map[string]account.InviteCode
	sessions map[uuid.UUID]account.Session
	settings map[string]json.RawMessage
}

func newMemAccountRepo() *memAccountRepo {
	return &memAccountRepo{
		users:    make(map[uuid.UUID]account.User),
		invites:  make(map[string]account.InviteCode),
		sessions: make(map[uuid.UUID]account.Session),
		settings: make(map[string]json.RawMessage),
	}
}

func (m *memAccountRepo) RegisterWithInvite(ctx context.Context, user account.User, code string) (account.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inv, ok := m.invites[code]
	if !ok || inv.Disabled {
		return account.User{}, domain.ErrInviteInvalid
	}
	if inv.ExpiresAt != nil && time.Now().UTC().After(*inv.ExpiresAt) {
		return account.User{}, domain.ErrInviteInvalid
	}
	if inv.MaxUses != nil && inv.UsedCount >= *inv.MaxUses {
		return account.User{}, domain.ErrInviteInvalid
	}
	for _, existing := range m.users {
		if existing.Email == user.Email || existing.Username == user.Username {
			return account.User{}, domain.ErrConflict
		}
	}
	inv.UsedCount++
	m.invites[code] = inv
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

func (m *memAccountRepo) AdminUpdateUser(ctx context.Context, userID uuid.UUID, role, status *string) (account.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return account.User{}, domain.ErrNotFound
	}
	if role != nil {
		u.Role = *role
	}
	if status != nil {
		u.Status = *status
	}
	m.users[userID] = u
	return u, nil
}

func (m *memAccountRepo) CreateSession(ctx context.Context, sess account.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sessions[sess.ID] = sess
	return nil
}

func (m *memAccountRepo) GetSessionUserState(_ context.Context, userID, sessionID uuid.UUID) (string, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[sessionID]
	u, userExists := m.users[userID]
	if !ok || !userExists || s.UserID != userID || s.RevokedAt != nil || !s.ExpiresAt.After(time.Now()) {
		return "", "", domain.ErrUnauthorized
	}
	return u.Role, u.Status, nil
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

func (m *memAccountRepo) CreateInviteCodes(ctx context.Context, codes []account.InviteCode) ([]account.InviteCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range codes {
		m.invites[c.Code] = c
	}
	return codes, nil
}

func (m *memAccountRepo) ListInviteCodes(ctx context.Context, limit, offset int) ([]account.InviteCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]account.InviteCode, 0, len(m.invites))
	for _, c := range m.invites {
		out = append(out, c)
	}
	return out, nil
}

func (m *memAccountRepo) GetInviteCode(ctx context.Context, codeID uuid.UUID) (account.InviteCode, []account.InviteRedemption, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.invites {
		if c.ID == codeID {
			return c, nil, nil
		}
	}
	return account.InviteCode{}, nil, domain.ErrNotFound
}

func (m *memAccountRepo) UpdateInviteCode(ctx context.Context, codeID uuid.UUID, disabled *bool, maxUses *int, expiresAt *time.Time, note *string) (account.InviteCode, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for code, c := range m.invites {
		if c.ID == codeID {
			if disabled != nil {
				c.Disabled = *disabled
			}
			if maxUses != nil {
				c.MaxUses = maxUses
			}
			if expiresAt != nil {
				c.ExpiresAt = expiresAt
			}
			if note != nil {
				c.Note = *note
			}
			m.invites[code] = c
			return c, nil
		}
	}
	return account.InviteCode{}, domain.ErrNotFound
}

func (m *memAccountRepo) DeleteInviteCode(ctx context.Context, codeID uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for code, c := range m.invites {
		if c.ID == codeID {
			delete(m.invites, code)
			return nil
		}
	}
	return domain.ErrNotFound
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

func TestInviteRegistrationAndAuthLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := newMemAccountRepo()
	tickets := &memTickets{}
	svc := account.NewService(repo, tickets, account.Config{
		JWTSecret: "test-jwt-secret-must-be-long-enough",
	})

	maxOne := 1
	codes, err := svc.CreateInviteCodes(ctx, id.New(), account.CreateInviteCodesInput{
		Code:    "YUKI-TEST-0001",
		MaxUses: &maxOne,
	})
	require.NoError(t, err)
	require.Len(t, codes, 1)

	// Registration without valid invite fails.
	_, err = svc.Register(ctx, account.RegisterInput{
		Email:      "bad@example.com",
		Username:   "baduser",
		Password:   "secret123",
		InviteCode: "WRONG-CODE",
	})
	require.ErrorIs(t, err, domain.ErrInviteInvalid)

	// Registration with valid invite succeeds.
	tokens, err := svc.Register(ctx, account.RegisterInput{
		Email:      "alice@example.com",
		Username:   "alice",
		Password:   "secret123",
		InviteCode: "YUKI-TEST-0001",
		Platform:   "ios",
	})
	require.NoError(t, err)
	require.NotEmpty(t, tokens.AccessToken)
	require.NotEmpty(t, tokens.RefreshToken)
	require.Equal(t, "alice", tokens.User.Username)

	// Second user using exhausted invite fails (atomic max_uses=1 enforcement).
	_, err = svc.Register(ctx, account.RegisterInput{
		Email:      "bob@example.com",
		Username:   "bob",
		Password:   "secret123",
		InviteCode: "YUKI-TEST-0001",
	})
	require.ErrorIs(t, err, domain.ErrInviteInvalid)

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

	role := account.RoleAdmin
	_, err = svc.AdminUpdateUser(ctx, claims.UserID, &role, nil)
	require.NoError(t, err)
	live, err := svc.ParseAccessToken(ctx, refreshed.AccessToken)
	require.NoError(t, err)
	require.Equal(t, account.RoleAdmin, live.Role)

	wsTicket, _, err = svc.IssueWSTicket(ctx, live)
	require.NoError(t, err)
	suspended := account.StatusSuspended
	_, err = svc.AdminUpdateUser(ctx, claims.UserID, nil, &suspended)
	require.NoError(t, err)
	_, err = svc.ParseAccessToken(ctx, refreshed.AccessToken)
	require.ErrorIs(t, err, domain.ErrUserSuspended)
	_, err = svc.ConsumeWSTicket(ctx, wsTicket)
	require.ErrorIs(t, err, domain.ErrUserSuspended)

	active := account.StatusActive
	_, err = svc.AdminUpdateUser(ctx, claims.UserID, nil, &active)
	require.NoError(t, err)
	wsTicket, _, err = svc.IssueWSTicket(ctx, live)
	require.NoError(t, err)
	require.NoError(t, svc.Logout(ctx, claims.SessionID, claims.UserID))
	_, err = svc.ParseAccessToken(ctx, refreshed.AccessToken)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
	_, err = svc.ConsumeWSTicket(ctx, wsTicket)
	require.ErrorIs(t, err, domain.ErrUnauthorized)
}

func TestUpdateMeMergesUserSettingsAndNormalizesInterests(t *testing.T) {
	ctx := context.Background()
	repo := newMemAccountRepo()
	svc := account.NewService(repo, &memTickets{}, account.Config{
		JWTSecret: "test-jwt-secret-must-be-long-enough",
	})

	_, err := svc.CreateInviteCodes(ctx, id.New(), account.CreateInviteCodesInput{Code: "YUKI-MERGE-1"})
	require.NoError(t, err)

	tokens, err := svc.Register(ctx, account.RegisterInput{
		Email:      "merge@example.com",
		Username:   "mergeuser",
		Password:   "secret123",
		InviteCode: "YUKI-MERGE-1",
		Timezone:   "Asia/Tokyo",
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
