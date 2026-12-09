package account

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	PrincipalUser  = "user"
	PrincipalAdmin = "admin"

	RoleUser       = "user"
	RoleAdmin      = "admin"
	RoleSuperAdmin = "super_admin"

	StatusActive    = "active"
	StatusSuspended = "suspended"
	StatusDeleted   = "deleted"

	OAuthProviderGitHub  = "github"
	OAuthProviderLinuxDo = "linuxdo"

	TokenPurposeEmailVerify   = "email_verify"
	TokenPurposePasswordReset = "password_reset"
)

// UserSettings stores per-user non-billing preferences such as timezone, locale,
// onboarding interest cards, and proactive friend chat preferences.
type UserSettings struct {
	Timezone            string   `json:"timezone,omitempty"`
	Locale              string   `json:"locale,omitempty"`
	Interests           []string `json:"interests,omitempty"`
	OnboardingCompleted *bool    `json:"onboarding_completed,omitempty"`
	ProactiveEnabled    *bool    `json:"proactive_enabled,omitempty"`
}

// IsProactiveEnabled reports whether spontaneous friend chat and news sharing are enabled (default true).
func (s UserSettings) IsProactiveEnabled() bool {
	return s.ProactiveEnabled == nil || *s.ProactiveEnabled
}

// User is the canonical end-user account entity (isolated in the `users` table).
type User struct {
	ID              uuid.UUID       `json:"id"`
	Email           string          `json:"email"`
	Username        string          `json:"username"`
	PasswordHash    string          `json:"-"`
	HasPassword     bool            `json:"has_password"`
	DisplayName     string          `json:"display_name"`
	AvatarAssetID   *uuid.UUID      `json:"avatar_asset_id,omitempty"`
	Status          string          `json:"status"`
	EmailVerified   bool            `json:"email_verified"`
	EmailVerifiedAt *time.Time      `json:"email_verified_at,omitempty"`
	TOTPEnabled     bool            `json:"totp_enabled"`
	TOTPSecretEnc   []byte          `json:"-"`
	RecoveryHashes  []string        `json:"-"`
	Settings        UserSettings    `json:"settings"`
	RawSettings     json.RawMessage `json:"-"`
	CreatedAt       time.Time       `json:"created_at"`
	UpdatedAt       time.Time       `json:"updated_at"`
}

// Admin is a platform operator account stored in the isolated `admins` table.
type Admin struct {
	ID             uuid.UUID `json:"id"`
	Email          string    `json:"email"`
	Username       string    `json:"username"`
	PasswordHash   string    `json:"-"`
	DisplayName    string    `json:"display_name"`
	Role           string    `json:"role"` // super_admin | admin
	Status         string    `json:"status"`
	TOTPEnabled    bool      `json:"totp_enabled"`
	TOTPSecretEnc  []byte    `json:"-"`
	RecoveryHashes []string  `json:"-"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Session represents one logged-in end-user device (Expo iOS/Android/Web).
type Session struct {
	ID               uuid.UUID  `json:"id"`
	UserID           uuid.UUID  `json:"user_id"`
	DeviceID         string     `json:"device_id"`
	DeviceName       string     `json:"device_name"`
	Platform         string     `json:"platform"`
	PushToken        string     `json:"push_token,omitempty"`
	RefreshTokenHash string     `json:"-"`
	ExpiresAt        time.Time  `json:"expires_at"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	LastSeenAt       time.Time  `json:"last_seen_at"`
	CreatedAt        time.Time  `json:"created_at"`
	IsCurrent        bool       `json:"is_current,omitempty"`
}

// AdminSession represents one logged-in administrator console session.
type AdminSession struct {
	ID               uuid.UUID  `json:"id"`
	AdminID          uuid.UUID  `json:"admin_id"`
	DeviceID         string     `json:"device_id"`
	DeviceName       string     `json:"device_name"`
	IPAddress        string     `json:"ip_address,omitempty"`
	UserAgent        string     `json:"user_agent,omitempty"`
	RefreshTokenHash string     `json:"-"`
	ExpiresAt        time.Time  `json:"expires_at"`
	RevokedAt        *time.Time `json:"revoked_at,omitempty"`
	LastSeenAt       time.Time  `json:"last_seen_at"`
	CreatedAt        time.Time  `json:"created_at"`
	IsCurrent        bool       `json:"is_current,omitempty"`
}

// AuthClaims holds parsed identity claims extracted from a valid JWT access token.
// UserID holds the subject UUID (user.id for PrincipalUser, admin.id for PrincipalAdmin).
type AuthClaims struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
	Principal string // PrincipalUser | PrincipalAdmin
	Role      string // "" for user; "admin" | "super_admin" for admin
}

// AuthTokens is returned upon end-user registration, login, MFA verification, or token refresh.
type AuthTokens struct {
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	User         User      `json:"user"`
	LocalDBKey   string    `json:"local_db_key,omitempty"`
	MFARequired  bool      `json:"mfa_required,omitempty"`
	MFAToken     string    `json:"mfa_token,omitempty"`
}

// AdminAuthTokens is returned upon administrator login, MFA verification, or token refresh.
type AdminAuthTokens struct {
	AccessToken  string    `json:"access_token,omitempty"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	Admin        Admin     `json:"admin"`
	MFARequired  bool      `json:"mfa_required,omitempty"`
	MFAToken     string    `json:"mfa_token,omitempty"`
}

// TOTPSetupResult is returned when initializing 2FA setup.
type TOTPSetupResult struct {
	Secret     string `json:"secret"`
	OTPAuthURI string `json:"otpauth_uri"`
}

// OAuthIdentity represents one linked external identity (GitHub or LinuxDo).
type OAuthIdentity struct {
	ID               uuid.UUID `json:"id"`
	UserID           uuid.UUID `json:"user_id"`
	Provider         string    `json:"provider"`
	ProviderUserID   string    `json:"provider_user_id"`
	ProviderUsername string    `json:"provider_username"`
	ProviderEmail    string    `json:"provider_email,omitempty"`
	AvatarURL        string    `json:"avatar_url,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// OAuthUserInfo is normalized profile data returned by an OAuth2 provider adapter.
type OAuthUserInfo struct {
	Provider       string
	ProviderUserID string
	Username       string
	DisplayName    string
	Email          string
	AvatarURL      string
}

// VerificationToken represents a single-use hashed email verification or password reset code.
type VerificationToken struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Purpose   string
	TokenHash string
	ExpiresAt time.Time
	UsedAt    *time.Time
	CreatedAt time.Time
}

// SystemSetting stores global key-value configuration managed by admins.
type SystemSetting struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedBy *uuid.UUID      `json:"updated_by,omitempty"`
	UpdatedAt time.Time       `json:"updated_at"`
}
