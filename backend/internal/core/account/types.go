package account

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

const (
	RoleUser  = "user"
	RoleAdmin = "admin"

	StatusActive    = "active"
	StatusSuspended = "suspended"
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

// User is the canonical account entity.
type User struct {
	ID            uuid.UUID       `json:"id"`
	Email         string          `json:"email"`
	Username      string          `json:"username"`
	PasswordHash  string          `json:"-"`
	DisplayName   string          `json:"display_name"`
	AvatarAssetID *uuid.UUID      `json:"avatar_asset_id,omitempty"`
	Role          string          `json:"role"`
	Status        string          `json:"status"`
	InvitedByCode string          `json:"invited_by_code,omitempty"`
	Settings      UserSettings    `json:"settings"`
	RawSettings   json.RawMessage `json:"-"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

// InviteCode gates user registration without a billing ledger.
type InviteCode struct {
	ID        uuid.UUID  `json:"id"`
	Code      string     `json:"code"`
	CreatedBy *uuid.UUID `json:"created_by,omitempty"`
	Note      string     `json:"note"`
	MaxUses   *int       `json:"max_uses,omitempty"`
	UsedCount int        `json:"used_count"`
	Disabled  bool       `json:"disabled"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

// InviteRedemption audits which user redeemed a given invite code.
type InviteRedemption struct {
	ID           int64     `json:"id"`
	InviteCodeID uuid.UUID `json:"invite_code_id"`
	UserID       uuid.UUID `json:"user_id"`
	Username     string    `json:"username,omitempty"`
	Email        string    `json:"email,omitempty"`
	RedeemedAt   time.Time `json:"redeemed_at"`
}

// Session represents one logged-in client device (Expo iOS/Android/Web or Admin Web).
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
}

// AuthClaims holds parsed identity claims extracted from a valid JWT access token.
type AuthClaims struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
	Role      string
}

// AuthTokens is returned upon registration, login, or token refresh.
type AuthTokens struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	User         User      `json:"user"`
}

// SystemSetting stores global key-value configuration managed by admins.
type SystemSetting struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedBy *uuid.UUID      `json:"updated_by,omitempty"`
	UpdatedAt time.Time       `json:"updated_at"`
}
