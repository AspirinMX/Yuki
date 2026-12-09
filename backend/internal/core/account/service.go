package account

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	JWTSecret     string
	EncryptionKey string
	AccessTTL     time.Duration
	RefreshTTL    time.Duration
	WSTicketTTL   time.Duration
	Mailer        EmailSender
	OAuth         OAuthProvider
}

// Service implements open multi-user registration, authentication, TOTP 2FA,
// OAuth2 login, email verification, password reset, device/session management,
// WS ticket issuance, and isolated admin account governance.
type Service struct {
	repo    Repository
	tickets TicketStore
	mailer  EmailSender
	oauth   OAuthProvider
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
		mailer:  cfg.Mailer,
		oauth:   cfg.OAuth,
		cfg:     cfg,
	}
}

// RegisterInput carries required registration fields.
type RegisterInput struct {
	Email       string   `json:"email"`
	Username    string   `json:"username"`
	Password    string   `json:"password"`
	DisplayName string   `json:"display_name"`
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
	if email == "" || !strings.Contains(email, "@") {
		return AuthTokens{}, domain.ValidationError("valid email is required")
	}
	if len(username) < 2 || len(username) > 64 {
		return AuthTokens{}, domain.ValidationError("username must be between 2 and 64 characters")
	}
	if len(in.Password) < 6 {
		return AuthTokens{}, domain.ValidationError("password must be at least 6 characters")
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
		ID:           id.New(),
		Email:        email,
		Username:     username,
		PasswordHash: hash,
		DisplayName:  displayName,
		Status:       StatusActive,
		Settings:     settings,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	created, err := s.repo.CreateUser(ctx, u)
	if err != nil {
		return AuthTokens{}, err
	}
	// Dispatch initial email verification code best-effort.
	_ = s.SendEmailVerification(ctx, created.ID)
	return s.issueSessionTokens(ctx, created, in.DeviceID, in.DeviceName, in.Platform)
}

// LoginInput carries credential login parameters.
type LoginInput struct {
	Identifier string `json:"identifier"` // email or username
	Email      string `json:"email"`      // alias for identifier
	Username   string `json:"username"`   // alias for identifier
	Password   string `json:"password"`
	TOTPCode   string `json:"totp_code,omitempty"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
}

// Login verifies credentials and issues a new session token pair (or MFA challenge when TOTP is enabled).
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
	if user.PasswordHash == "" {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	ok, err := crypto.VerifyPassword(in.Password, user.PasswordHash)
	if err != nil || !ok {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	if user.TOTPEnabled {
		if strings.TrimSpace(in.TOTPCode) == "" {
			mfaToken, mfaErr := s.signMFAToken(user.ID, PrincipalUser)
			if mfaErr != nil {
				return AuthTokens{}, mfaErr
			}
			return AuthTokens{User: user, MFARequired: true, MFAToken: mfaToken}, nil
		}
		valid, nextRec, consumed := s.verifyTOTPOrRecovery(user.TOTPSecretEnc, user.RecoveryHashes, in.TOTPCode)
		if !valid {
			return AuthTokens{}, domain.ErrUnauthorized
		}
		if consumed {
			_ = s.repo.UpdateUserTOTP(ctx, user.ID, user.TOTPSecretEnc, true, nextRec)
		}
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

	accessToken, accessExp, err := s.signAccessToken(user.ID, sess.ID, PrincipalUser, "")
	if err != nil {
		return AuthTokens{}, err
	}
	localKey, err := s.EnsureLocalDBKey(ctx, user.ID)
	if err != nil {
		return AuthTokens{}, err
	}
	return AuthTokens{
		AccessToken:  accessToken,
		RefreshToken: newRefresh,
		ExpiresAt:    accessExp,
		User:         user,
		LocalDBKey:   localKey,
	}, nil
}

// Logout revokes the active end-user session.
func (s *Service) Logout(ctx context.Context, sessionID, userID uuid.UUID) error {
	return s.repo.RevokeSession(ctx, sessionID, userID)
}

// ParseAccessToken validates an end-user JWT and resolves the live user session state.
// Admin tokens are explicitly rejected.
func (s *Service) ParseAccessToken(ctx context.Context, tokenString string) (AuthClaims, error) {
	uid, sid, principal, err := s.parseRawJWT(tokenString)
	if err != nil || principal != PrincipalUser {
		return AuthClaims{}, domain.ErrUnauthorized
	}
	return s.ValidateSession(ctx, uid, sid)
}

// ValidateSession resolves the live status for an end-user session.
func (s *Service) ValidateSession(ctx context.Context, userID, sessionID uuid.UUID) (AuthClaims, error) {
	status, err := s.repo.GetSessionUserState(ctx, userID, sessionID)
	if err != nil {
		return AuthClaims{}, err
	}
	if status != StatusActive {
		return AuthClaims{}, domain.ErrUserSuspended
	}
	return AuthClaims{UserID: userID, SessionID: sessionID, Principal: PrincipalUser}, nil
}

// ===== Isolated Admin Authentication & Account Management =====

// AdminLoginInput carries administrator credential login fields.
type AdminLoginInput struct {
	Identifier string `json:"identifier"`
	Email      string `json:"email"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	TOTPCode   string `json:"totp_code,omitempty"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	IPAddress  string `json:"-"`
	UserAgent  string `json:"-"`
}

// CreateAdminInput carries fields for provisioning a new administrator account.
type CreateAdminInput struct {
	Email       string `json:"email"`
	Username    string `json:"username"`
	Password    string `json:"password"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"` // admin | super_admin
}

// AdminLogin authenticates an administrator against the isolated `admins` table.
func (s *Service) AdminLogin(ctx context.Context, in AdminLoginInput) (AdminAuthTokens, error) {
	identifier := strings.TrimSpace(in.Identifier)
	if identifier == "" {
		identifier = strings.TrimSpace(in.Email)
	}
	if identifier == "" {
		identifier = strings.TrimSpace(in.Username)
	}
	if identifier == "" || in.Password == "" {
		return AdminAuthTokens{}, domain.ErrUnauthorized
	}
	admin, err := s.repo.GetAdminByEmailOrUsername(ctx, strings.ToLower(identifier))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return AdminAuthTokens{}, domain.ErrUnauthorized
		}
		return AdminAuthTokens{}, err
	}
	if admin.Status != StatusActive {
		return AdminAuthTokens{}, domain.ErrUserSuspended
	}
	ok, err := crypto.VerifyPassword(in.Password, admin.PasswordHash)
	if err != nil || !ok {
		return AdminAuthTokens{}, domain.ErrUnauthorized
	}
	if admin.TOTPEnabled {
		if strings.TrimSpace(in.TOTPCode) == "" {
			mfaToken, mfaErr := s.signMFAToken(admin.ID, PrincipalAdmin)
			if mfaErr != nil {
				return AdminAuthTokens{}, mfaErr
			}
			return AdminAuthTokens{Admin: admin, MFARequired: true, MFAToken: mfaToken}, nil
		}
		valid, nextRec, consumed := s.verifyTOTPOrRecovery(admin.TOTPSecretEnc, admin.RecoveryHashes, in.TOTPCode)
		if !valid {
			return AdminAuthTokens{}, domain.ErrUnauthorized
		}
		if consumed {
			_ = s.repo.UpdateAdminTOTP(ctx, admin.ID, admin.TOTPSecretEnc, true, nextRec)
		}
	}
	return s.issueAdminSessionTokens(ctx, admin, in.DeviceID, in.DeviceName, in.IPAddress, in.UserAgent)
}

// AdminRefresh rotates an administrator refresh token against `admin_sessions`.
func (s *Service) AdminRefresh(ctx context.Context, refreshToken string) (AdminAuthTokens, error) {
	raw := strings.TrimSpace(refreshToken)
	if raw == "" {
		return AdminAuthTokens{}, domain.ErrUnauthorized
	}
	oldHash := crypto.SHA256Hex([]byte(raw))
	sess, err := s.repo.GetAdminSessionByRefreshHash(ctx, oldHash)
	if errors.Is(err, domain.ErrNotFound) {
		return AdminAuthTokens{}, domain.ErrUnauthorized
	}
	if err != nil {
		return AdminAuthTokens{}, fmt.Errorf("load admin refresh session: %w", err)
	}
	if sess.RevokedAt != nil || time.Now().UTC().After(sess.ExpiresAt) {
		return AdminAuthTokens{}, domain.ErrUnauthorized
	}
	admin, err := s.repo.GetAdminByID(ctx, sess.AdminID)
	if errors.Is(err, domain.ErrNotFound) {
		return AdminAuthTokens{}, domain.ErrUnauthorized
	}
	if err != nil {
		return AdminAuthTokens{}, fmt.Errorf("load admin account: %w", err)
	}
	if admin.Status != StatusActive {
		return AdminAuthTokens{}, domain.ErrUserSuspended
	}
	newRefresh, err := crypto.RandomToken(32)
	if err != nil {
		return AdminAuthTokens{}, err
	}
	newHash := crypto.SHA256Hex([]byte(newRefresh))
	newRefreshExp := time.Now().UTC().Add(s.cfg.RefreshTTL)
	if err := s.repo.RotateAdminSessionRefresh(ctx, sess.ID, oldHash, newHash, newRefreshExp); err != nil {
		return AdminAuthTokens{}, err
	}
	accessToken, accessExp, err := s.signAccessToken(admin.ID, sess.ID, PrincipalAdmin, admin.Role)
	if err != nil {
		return AdminAuthTokens{}, err
	}
	return AdminAuthTokens{
		AccessToken:  accessToken,
		RefreshToken: newRefresh,
		ExpiresAt:    accessExp,
		Admin:        admin,
	}, nil
}

// AdminLogout revokes an administrator session.
func (s *Service) AdminLogout(ctx context.Context, sessionID, adminID uuid.UUID) error {
	return s.repo.RevokeAdminSession(ctx, sessionID, adminID)
}

// ParseAdminAccessToken validates an admin JWT and verifies live state in `admin_sessions JOIN admins`.
// End-user tokens are explicitly rejected.
func (s *Service) ParseAdminAccessToken(ctx context.Context, tokenString string) (AuthClaims, error) {
	aid, sid, principal, err := s.parseRawJWT(tokenString)
	if err != nil || principal != PrincipalAdmin {
		return AuthClaims{}, domain.ErrUnauthorized
	}
	return s.ValidateAdminSession(ctx, aid, sid)
}

// ValidateAdminSession verifies live admin session state in `admin_sessions JOIN admins`.
func (s *Service) ValidateAdminSession(ctx context.Context, adminID, sessionID uuid.UUID) (AuthClaims, error) {
	role, status, err := s.repo.GetAdminSessionState(ctx, adminID, sessionID)
	if err != nil {
		return AuthClaims{}, err
	}
	if status != StatusActive {
		return AuthClaims{}, domain.ErrUserSuspended
	}
	return AuthClaims{UserID: adminID, SessionID: sessionID, Principal: PrincipalAdmin, Role: role}, nil
}

// GetAdminMe returns the authenticated administrator's profile.
func (s *Service) GetAdminMe(ctx context.Context, adminID uuid.UUID) (Admin, error) {
	return s.repo.GetAdminByID(ctx, adminID)
}

// ListAdmins returns paginated administrator accounts from `admins`.
func (s *Service) ListAdmins(ctx context.Context, query string, limit, offset int) ([]Admin, int, error) {
	limit = pagination.ClampLimit(limit, 50, 200)
	if offset < 0 {
		offset = 0
	}
	return s.repo.ListAdmins(ctx, strings.TrimSpace(query), limit, offset)
}

// CreateAdmin provisions a new administrator account in the `admins` table.
func (s *Service) CreateAdmin(ctx context.Context, in CreateAdminInput) (Admin, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	username := strings.TrimSpace(in.Username)
	if email == "" || !strings.Contains(email, "@") {
		return Admin{}, domain.ValidationError("valid email is required")
	}
	if len(username) < 2 || len(username) > 64 {
		return Admin{}, domain.ValidationError("username must be between 2 and 64 characters")
	}
	if len(in.Password) < 8 {
		return Admin{}, domain.ValidationError("admin password must be at least 8 characters")
	}
	role := strings.TrimSpace(in.Role)
	if role == "" {
		role = RoleAdmin
	}
	if role != RoleAdmin && role != RoleSuperAdmin {
		return Admin{}, domain.ValidationError("invalid admin role %q", role)
	}
	hash, err := crypto.HashPassword(in.Password)
	if err != nil {
		return Admin{}, domain.ValidationError("%v", err)
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		displayName = username
	}
	now := time.Now().UTC()
	return s.repo.CreateAdmin(ctx, Admin{
		ID:           id.New(),
		Email:        email,
		Username:     username,
		PasswordHash: hash,
		DisplayName:  displayName,
		Role:         role,
		Status:       StatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	})
}

// UpdateAdmin updates an administrator's display name, role, or status.
func (s *Service) UpdateAdmin(ctx context.Context, adminID uuid.UUID, displayName, role, status *string) (Admin, error) {
	if role != nil && *role != RoleAdmin && *role != RoleSuperAdmin {
		return Admin{}, domain.ValidationError("invalid admin role %q", *role)
	}
	if status != nil && *status != StatusActive && *status != StatusSuspended {
		return Admin{}, domain.ValidationError("invalid status %q", *status)
	}
	return s.repo.UpdateAdmin(ctx, adminID, displayName, role, status)
}

func (s *Service) parseRawJWT(tokenString string) (subjectID, sessionID uuid.UUID, principal string, err error) {
	tok, err := jwt.Parse(tokenString, func(*jwt.Token) (any, error) {
		return []byte(s.cfg.JWTSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil || !tok.Valid {
		return uuid.Nil, uuid.Nil, "", domain.ErrUnauthorized
	}
	mapClaims, ok := tok.Claims.(jwt.MapClaims)
	if !ok {
		return uuid.Nil, uuid.Nil, "", domain.ErrUnauthorized
	}
	subStr, _ := mapClaims["sub"].(string)
	sidStr, _ := mapClaims["sid"].(string)
	typStr, _ := mapClaims["typ"].(string)
	if typStr == "" {
		typStr = PrincipalUser
	}
	uid, err := id.Parse(subStr)
	if err != nil {
		return uuid.Nil, uuid.Nil, "", domain.ErrUnauthorized
	}
	sid, err := id.Parse(sidStr)
	if err != nil {
		return uuid.Nil, uuid.Nil, "", domain.ErrUnauthorized
	}
	return uid, sid, typStr, nil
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

func (s *Service) ListUsers(ctx context.Context, query string, limit, offset int) ([]User, int, error) {
	limit = pagination.ClampLimit(limit, 50, 200)
	if offset < 0 {
		offset = 0
	}
	return s.repo.ListUsers(ctx, strings.TrimSpace(query), limit, offset)
}

func (s *Service) AdminUpdateUserStatus(ctx context.Context, userID uuid.UUID, status string) (User, error) {
	if status != StatusActive && status != StatusSuspended {
		return User{}, domain.ValidationError("invalid status %q", status)
	}
	return s.repo.AdminUpdateUserStatus(ctx, userID, status)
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
	accessToken, accessExp, err := s.signAccessToken(user.ID, sess.ID, PrincipalUser, "")
	if err != nil {
		return AuthTokens{}, err
	}
	localKey, err := s.EnsureLocalDBKey(ctx, user.ID)
	if err != nil {
		return AuthTokens{}, err
	}
	return AuthTokens{
		AccessToken:  accessToken,
		RefreshToken: refreshRaw,
		ExpiresAt:    accessExp,
		User:         user,
		LocalDBKey:   localKey,
	}, nil
}

func (s *Service) issueAdminSessionTokens(ctx context.Context, admin Admin, deviceID, deviceName, ipAddress, userAgent string) (AdminAuthTokens, error) {
	refreshRaw, err := crypto.RandomToken(32)
	if err != nil {
		return AdminAuthTokens{}, err
	}
	now := time.Now().UTC()
	sess := AdminSession{
		ID:               id.New(),
		AdminID:          admin.ID,
		DeviceID:         strings.TrimSpace(deviceID),
		DeviceName:       strings.TrimSpace(deviceName),
		IPAddress:        strings.TrimSpace(ipAddress),
		UserAgent:        strings.TrimSpace(userAgent),
		RefreshTokenHash: crypto.SHA256Hex([]byte(refreshRaw)),
		ExpiresAt:        now.Add(s.cfg.RefreshTTL),
		LastSeenAt:       now,
		CreatedAt:        now,
	}
	if err := s.repo.CreateAdminSession(ctx, sess); err != nil {
		return AdminAuthTokens{}, err
	}
	accessToken, accessExp, err := s.signAccessToken(admin.ID, sess.ID, PrincipalAdmin, admin.Role)
	if err != nil {
		return AdminAuthTokens{}, err
	}
	return AdminAuthTokens{
		AccessToken:  accessToken,
		RefreshToken: refreshRaw,
		ExpiresAt:    accessExp,
		Admin:        admin,
	}, nil
}

// EnsureLocalDBKey returns the user's stable 32-byte (64-char hex) local SQLite
// encryption key, lazily generating and wrapping it with AES-256-GCM on first use.
func (s *Service) EnsureLocalDBKey(ctx context.Context, userID uuid.UUID) (string, error) {
	kekSource := strings.TrimSpace(s.cfg.EncryptionKey)
	if kekSource == "" {
		kekSource = strings.TrimSpace(s.cfg.JWTSecret)
	}
	kek := crypto.DeriveKey32(kekSource)

	rawCandidate := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, rawCandidate); err != nil {
		return "", fmt.Errorf("generate local db key: %w", err)
	}
	candidateEnc, err := crypto.EncryptAESGCM(kek, rawCandidate)
	if err != nil {
		return "", fmt.Errorf("wrap local db key: %w", err)
	}
	storedEnc, err := s.repo.GetOrInitLocalDBKey(ctx, userID, candidateEnc)
	if err != nil {
		return "", fmt.Errorf("persist local db key: %w", err)
	}
	plain, err := crypto.DecryptAESGCM(kek, storedEnc)
	if err != nil {
		return "", fmt.Errorf("unwrap local db key: %w", err)
	}
	return hex.EncodeToString(plain), nil
}

func (s *Service) signAccessToken(subjectID, sessionID uuid.UUID, principal, role string) (string, time.Time, error) {
	now := time.Now().UTC()
	exp := now.Add(s.cfg.AccessTTL)
	claims := jwt.MapClaims{
		"sub": subjectID.String(),
		"sid": sessionID.String(),
		"typ": principal,
		"iat": now.Unix(),
		"exp": exp.Unix(),
	}
	if role != "" {
		claims["role"] = role
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(s.cfg.JWTSecret))
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign access token: %w", err)
	}
	return signed, exp, nil
}

func normalizePlatform(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "ios", "android", "web":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "web"
	}
}
