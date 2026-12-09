package account

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/proactive"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
	"github.com/AspirinMX/yuki/pkg/pagination"
)

// Config configures token lifetimes and signing secret for the account service.
type Config struct {
	JWTSecret   string
	AccessTTL   time.Duration
	RefreshTTL  time.Duration
	WSTicketTTL time.Duration
}

// Service implements multi-user registration (invite-gated), authentication,
// device/push token management, WS ticket issuance, and admin account governance.
type Service struct {
	repo    Repository
	tickets TicketStore
	cfg     Config
}

// NewService constructs an account Service.
func NewService(repo Repository, tickets TicketStore, cfg Config) *Service {
	if cfg.AccessTTL <= 0 {
		cfg.AccessTTL = 15 * time.Minute
	}
	if cfg.RefreshTTL <= 0 {
		cfg.RefreshTTL = 30 * 24 * time.Hour
	}
	if cfg.WSTicketTTL <= 0 {
		cfg.WSTicketTTL = 30 * time.Second
	}
	return &Service{
		repo:    repo,
		tickets: tickets,
		cfg:     cfg,
	}
}

// RegisterInput carries required invite-code registration fields.
type RegisterInput struct {
	Email       string   `json:"email"`
	Username    string   `json:"username"`
	Password    string   `json:"password"`
	DisplayName string   `json:"display_name"`
	InviteCode  string   `json:"invite_code"`
	DeviceID    string   `json:"device_id"`
	DeviceName  string   `json:"device_name"`
	Platform    string   `json:"platform"`
	Timezone    string   `json:"timezone"`
	Interests   []string `json:"interests,omitempty"`
}

// Register creates a new user after atomically redeeming a valid invite code.
func (s *Service) Register(ctx context.Context, in RegisterInput) (AuthTokens, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	username := strings.TrimSpace(in.Username)
	code := strings.TrimSpace(in.InviteCode)
	if email == "" || !strings.Contains(email, "@") {
		return AuthTokens{}, domain.ValidationError("valid email is required")
	}
	if len(username) < 2 || len(username) > 64 {
		return AuthTokens{}, domain.ValidationError("username must be between 2 and 64 characters")
	}
	if len(in.Password) < 6 {
		return AuthTokens{}, domain.ValidationError("password must be at least 6 characters")
	}
	if code == "" {
		return AuthTokens{}, domain.ErrInviteInvalid
	}
	hash, err := crypto.HashPassword(in.Password)
	if err != nil {
		return AuthTokens{}, domain.ValidationError("%v", err)
	}
	tz := strings.TrimSpace(in.Timezone)
	if tz == "" {
		tz = "Asia/Shanghai"
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		displayName = username
	}
	now := time.Now().UTC()
	settings := UserSettings{
		Timezone: tz,
		Locale:   "zh-CN",
	}
	if normalized := proactive.NormalizeInterests(in.Interests); len(normalized) > 0 {
		done := true
		settings.Interests = normalized
		settings.OnboardingCompleted = &done
	}
	u := User{
		ID:            id.New(),
		Email:         email,
		Username:      username,
		PasswordHash:  hash,
		DisplayName:   displayName,
		Role:          RoleUser,
		Status:        StatusActive,
		InvitedByCode: code,
		Settings:      settings,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	created, err := s.repo.RegisterWithInvite(ctx, u, code)
	if err != nil {
		return AuthTokens{}, err
	}
	return s.issueSessionTokens(ctx, created, in.DeviceID, in.DeviceName, in.Platform)
}

// LoginInput carries credential login parameters.
type LoginInput struct {
	Identifier string `json:"identifier"` // email or username
	Email      string `json:"email"`      // alias for identifier
	Username   string `json:"username"`   // alias for identifier
	Password   string `json:"password"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
}

// Login verifies credentials and issues a new session token pair.
func (s *Service) Login(ctx context.Context, in LoginInput) (AuthTokens, error) {
	identifier := strings.TrimSpace(in.Identifier)
	if identifier == "" {
		identifier = strings.TrimSpace(in.Email)
	}
	if identifier == "" {
		identifier = strings.TrimSpace(in.Username)
	}
	if identifier == "" || in.Password == "" {
		return AuthTokens{}, domain.ErrUnauthorized
	}

	user, err := s.repo.GetUserByEmailOrUsername(ctx, strings.ToLower(identifier))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return AuthTokens{}, domain.ErrUnauthorized
		}
		return AuthTokens{}, err
	}
	if user.Status != StatusActive {
		return AuthTokens{}, domain.ErrUserSuspended
	}
	ok, err := crypto.VerifyPassword(in.Password, user.PasswordHash)
	if err != nil || !ok {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	return s.issueSessionTokens(ctx, user, in.DeviceID, in.DeviceName, in.Platform)
}

// Refresh rotates a valid refresh token and issues a fresh access/refresh token pair.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (AuthTokens, error) {
	raw := strings.TrimSpace(refreshToken)
	if raw == "" {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	oldHash := crypto.SHA256Hex([]byte(raw))
	sess, err := s.repo.GetSessionByRefreshHash(ctx, oldHash)
	if errors.Is(err, domain.ErrNotFound) {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	if err != nil {
		return AuthTokens{}, fmt.Errorf("load refresh session: %w", err)
	}
	if sess.RevokedAt != nil || time.Now().UTC().After(sess.ExpiresAt) {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	user, err := s.repo.GetUserByID(ctx, sess.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	if err != nil {
		return AuthTokens{}, fmt.Errorf("load refresh account: %w", err)
	}
	if user.Status != StatusActive {
		return AuthTokens{}, domain.ErrUserSuspended
	}

	newRefresh, err := crypto.RandomToken(32)
	if err != nil {
		return AuthTokens{}, err
	}
	newHash := crypto.SHA256Hex([]byte(newRefresh))
	newRefreshExp := time.Now().UTC().Add(s.cfg.RefreshTTL)
	if err := s.repo.RotateSessionRefresh(ctx, sess.ID, oldHash, newHash, newRefreshExp); err != nil {
		return AuthTokens{}, err
	}

	accessToken, accessExp, err := s.signAccessToken(user.ID, sess.ID, user.Role)
	if err != nil {
		return AuthTokens{}, err
	}
	return AuthTokens{
		AccessToken:  accessToken,
		RefreshToken: newRefresh,
		ExpiresAt:    accessExp,
		User:         user,
	}, nil
}

// Logout revokes the active session.
func (s *Service) Logout(ctx context.Context, sessionID, userID uuid.UUID) error {
	return s.repo.RevokeSession(ctx, sessionID, userID)
}

// ParseAccessToken validates the JWT and resolves the current session and account state.
func (s *Service) ParseAccessToken(ctx context.Context, tokenString string) (AuthClaims, error) {
	tok, err := jwt.Parse(tokenString, func(*jwt.Token) (any, error) {
		return []byte(s.cfg.JWTSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil || !tok.Valid {
		return AuthClaims{}, domain.ErrUnauthorized
	}
	mapClaims, ok := tok.Claims.(jwt.MapClaims)
	if !ok {
		return AuthClaims{}, domain.ErrUnauthorized
	}
	subStr, _ := mapClaims["sub"].(string)
	sidStr, _ := mapClaims["sid"].(string)
	uid, err := id.Parse(subStr)
	if err != nil {
		return AuthClaims{}, domain.ErrUnauthorized
	}
	sid, err := id.Parse(sidStr)
	if err != nil {
		return AuthClaims{}, domain.ErrUnauthorized
	}
	return s.ValidateSession(ctx, uid, sid)
}

// ValidateSession resolves the live role for a session belonging to the given account.
func (s *Service) ValidateSession(ctx context.Context, userID, sessionID uuid.UUID) (AuthClaims, error) {
	role, status, err := s.repo.GetSessionUserState(ctx, userID, sessionID)
	if err != nil {
		return AuthClaims{}, err
	}
	if status != StatusActive {
		return AuthClaims{}, domain.ErrUserSuspended
	}
	return AuthClaims{UserID: userID, SessionID: sessionID, Role: role}, nil
}

// IssueWSTicket generates a 30-second one-time WebSocket handshake ticket stored in Redis.
func (s *Service) IssueWSTicket(ctx context.Context, session AuthClaims) (string, time.Time, error) {
	if s.tickets == nil {
		return "", time.Time{}, errors.New("ws ticket store is not configured")
	}
	ticket, err := crypto.RandomToken(24)
	if err != nil {
		return "", time.Time{}, err
	}
	if err := s.tickets.SaveWSTicket(ctx, ticket, session, s.cfg.WSTicketTTL); err != nil {
		return "", time.Time{}, err
	}
	return ticket, time.Now().UTC().Add(s.cfg.WSTicketTTL), nil
}

// ConsumeWSTicket atomically consumes a one-time WebSocket ticket and verifies its session.
func (s *Service) ConsumeWSTicket(ctx context.Context, ticket string) (AuthClaims, error) {
	if s.tickets == nil || strings.TrimSpace(ticket) == "" {
		return AuthClaims{}, domain.ErrUnauthorized
	}
	session, err := s.tickets.ConsumeWSTicket(ctx, strings.TrimSpace(ticket))
	if err != nil {
		return AuthClaims{}, err
	}
	return s.ValidateSession(ctx, session.UserID, session.SessionID)
}

// GetMe returns the authenticated user's profile.
func (s *Service) GetMe(ctx context.Context, userID uuid.UUID) (User, error) {
	return s.repo.GetUserByID(ctx, userID)
}

// UpdateMe updates display name, avatar, or merges partial settings for the authenticated user.
func (s *Service) UpdateMe(ctx context.Context, userID uuid.UUID, displayName *string, avatarAssetID *uuid.UUID, settings *UserSettings) (User, error) {
	var mergedSettings *UserSettings
	if settings != nil {
		existing, err := s.repo.GetUserByID(ctx, userID)
		if err != nil {
			return User{}, err
		}
		merged := existing.Settings
		if tz := strings.TrimSpace(settings.Timezone); tz != "" {
			merged.Timezone = tz
		}
		if loc := strings.TrimSpace(settings.Locale); loc != "" {
			merged.Locale = loc
		}
		if settings.Interests != nil {
			normalized := proactive.NormalizeInterests(settings.Interests)
			if normalized == nil {
				normalized = []string{}
			}
			merged.Interests = normalized
		}
		if settings.OnboardingCompleted != nil {
			v := *settings.OnboardingCompleted
			merged.OnboardingCompleted = &v
		}
		if settings.ProactiveEnabled != nil {
			v := *settings.ProactiveEnabled
			merged.ProactiveEnabled = &v
		}
		mergedSettings = &merged
	}
	return s.repo.UpdateUserProfile(ctx, userID, displayName, avatarAssetID, mergedSettings)
}

// UpsertPushToken binds or removes an Expo Push Token for a user's device.
func (s *Service) UpsertPushToken(ctx context.Context, userID uuid.UUID, deviceID, pushToken string) error {
	if strings.TrimSpace(deviceID) == "" {
		return domain.ValidationError("device_id is required")
	}
	return s.repo.UpsertDevicePushToken(ctx, userID, strings.TrimSpace(deviceID), strings.TrimSpace(pushToken))
}

// ListActivePushTokens returns non-empty push tokens across the user's active devices.
func (s *Service) ListActivePushTokens(ctx context.Context, userID uuid.UUID) ([]string, error) {
	return s.repo.ListActivePushTokens(ctx, userID)
}

// CreateInviteCodesInput defines admin single/batch invite code generation parameters.
type CreateInviteCodesInput struct {
	Code      string     `json:"code"`
	Prefix    string     `json:"prefix"`
	Count     int        `json:"count"`
	Note      string     `json:"note"`
	MaxUses   *int       `json:"max_uses"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// CreateInviteCodes creates one or multiple invite codes (admin only).
func (s *Service) CreateInviteCodes(ctx context.Context, adminID uuid.UUID, in CreateInviteCodesInput) ([]InviteCode, error) {
	count := in.Count
	if count <= 0 {
		count = 1
	}
	if count > 100 {
		return nil, domain.ValidationError("count must be <= 100")
	}
	if in.MaxUses != nil && *in.MaxUses <= 0 {
		return nil, domain.ValidationError("max_uses must be positive when set")
	}
	now := time.Now().UTC()
	codes := make([]InviteCode, 0, count)
	for i := 0; i < count; i++ {
		c := strings.TrimSpace(in.Code)
		if c == "" || count > 1 {
			gen, err := crypto.RandomInviteCode(in.Prefix)
			if err != nil {
				return nil, err
			}
			c = gen
		}
		codes = append(codes, InviteCode{
			ID:        id.New(),
			Code:      c,
			CreatedBy: &adminID,
			Note:      strings.TrimSpace(in.Note),
			MaxUses:   in.MaxUses,
			ExpiresAt: in.ExpiresAt,
			CreatedAt: now,
		})
	}
	return s.repo.CreateInviteCodes(ctx, codes)
}

func (s *Service) ListInviteCodes(ctx context.Context, limit, offset int) ([]InviteCode, error) {
	limit = pagination.ClampLimit(limit, 50, 200)
	if offset < 0 {
		offset = 0
	}
	return s.repo.ListInviteCodes(ctx, limit, offset)
}

func (s *Service) GetInviteCode(ctx context.Context, codeID uuid.UUID) (InviteCode, []InviteRedemption, error) {
	return s.repo.GetInviteCode(ctx, codeID)
}

func (s *Service) UpdateInviteCode(ctx context.Context, codeID uuid.UUID, disabled *bool, maxUses *int, expiresAt *time.Time, note *string) (InviteCode, error) {
	if maxUses != nil && *maxUses <= 0 {
		return InviteCode{}, domain.ValidationError("max_uses must be positive")
	}
	return s.repo.UpdateInviteCode(ctx, codeID, disabled, maxUses, expiresAt, note)
}

func (s *Service) DeleteInviteCode(ctx context.Context, codeID uuid.UUID) error {
	return s.repo.DeleteInviteCode(ctx, codeID)
}

func (s *Service) ListUsers(ctx context.Context, query string, limit, offset int) ([]User, int, error) {
	limit = pagination.ClampLimit(limit, 50, 200)
	if offset < 0 {
		offset = 0
	}
	return s.repo.ListUsers(ctx, strings.TrimSpace(query), limit, offset)
}

func (s *Service) AdminUpdateUser(ctx context.Context, userID uuid.UUID, role, status *string) (User, error) {
	if role != nil && *role != RoleUser && *role != RoleAdmin {
		return User{}, domain.ValidationError("invalid role %q", *role)
	}
	if status != nil && *status != StatusActive && *status != StatusSuspended {
		return User{}, domain.ValidationError("invalid status %q", *status)
	}
	return s.repo.AdminUpdateUser(ctx, userID, role, status)
}

func (s *Service) GetSettings(ctx context.Context) (map[string]json.RawMessage, error) {
	return s.repo.ListSettings(ctx)
}

func (s *Service) UpdateSettings(ctx context.Context, adminID uuid.UUID, updates map[string]json.RawMessage) error {
	if len(updates) == 0 {
		return domain.ValidationError("no settings provided")
	}
	// Validate every role reasoning effort present in global settings.
	for _, key := range []string{
		"default_reasoning_effort", "reviewer_reasoning_effort", "curator_reasoning_effort",
		"compact_reasoning_effort", "summary_reasoning_effort",
	} {
		raw, ok := updates[key]
		if !ok {
			continue
		}
		var effort string
		if err := json.Unmarshal(raw, &effort); err != nil {
			return domain.ValidationError("%s must be a string", key)
		}
		if _, err := domain.ParseReasoningEffort(effort); err != nil {
			return err
		}
	}
	return s.repo.UpsertSettings(ctx, updates, adminID)
}

func (s *Service) issueSessionTokens(ctx context.Context, user User, deviceID, deviceName, platform string) (AuthTokens, error) {
	if strings.TrimSpace(deviceID) == "" {
		deviceID = id.New().String()
	}
	platform = normalizePlatform(platform)
	refreshRaw, err := crypto.RandomToken(32)
	if err != nil {
		return AuthTokens{}, err
	}
	now := time.Now().UTC()
	sess := Session{
		ID:               id.New(),
		UserID:           user.ID,
		DeviceID:         strings.TrimSpace(deviceID),
		DeviceName:       strings.TrimSpace(deviceName),
		Platform:         platform,
		RefreshTokenHash: crypto.SHA256Hex([]byte(refreshRaw)),
		ExpiresAt:        now.Add(s.cfg.RefreshTTL),
		LastSeenAt:       now,
		CreatedAt:        now,
	}
	if err := s.repo.CreateSession(ctx, sess); err != nil {
		return AuthTokens{}, err
	}
	accessToken, accessExp, err := s.signAccessToken(user.ID, sess.ID, user.Role)
	if err != nil {
		return AuthTokens{}, err
	}
	return AuthTokens{
		AccessToken:  accessToken,
		RefreshToken: refreshRaw,
		ExpiresAt:    accessExp,
		User:         user,
	}, nil
}

func (s *Service) signAccessToken(userID, sessionID uuid.UUID, role string) (string, time.Time, error) {
	now := time.Now().UTC()
	exp := now.Add(s.cfg.AccessTTL)
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":  userID.String(),
		"sid":  sessionID.String(),
		"role": role,
		"iat":  now.Unix(),
		"exp":  exp.Unix(),
	})
	signed, err := token.SignedString([]byte(s.cfg.JWTSecret))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign access token: %w", err)
	}
	return signed, exp, nil
}

func normalizePlatform(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ios", "android", "web", "admin_web":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "web"
	}
}
