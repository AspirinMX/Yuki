package account

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Repository abstracts PostgreSQL persistence for accounts, invites, sessions, and system settings.
type Repository interface {
	// Registration & Users
	RegisterWithInvite(ctx context.Context, user User, inviteCode string) (User, error)
	GetUserByID(ctx context.Context, id uuid.UUID) (User, error)
	GetUserByEmailOrUsername(ctx context.Context, identifier string) (User, error)
	UpdateUserProfile(ctx context.Context, userID uuid.UUID, displayName *string, avatarAssetID *uuid.UUID, settings *UserSettings) (User, error)
	ListUsers(ctx context.Context, query string, limit, offset int) ([]User, int, error)
	AdminUpdateUser(ctx context.Context, userID uuid.UUID, role, status *string) (User, error)

	// Sessions & Push Tokens
	CreateSession(ctx context.Context, session Session) error
	GetSessionUserState(ctx context.Context, userID, sessionID uuid.UUID) (role, status string, err error)
	GetSessionByRefreshHash(ctx context.Context, hash string) (Session, error)
	RotateSessionRefresh(ctx context.Context, sessionID uuid.UUID, oldHash, newHash string, newExpiresAt time.Time) error
	RevokeSession(ctx context.Context, sessionID, userID uuid.UUID) error
	UpsertDevicePushToken(ctx context.Context, userID uuid.UUID, deviceID, pushToken string) error
	ListActivePushTokens(ctx context.Context, userID uuid.UUID) ([]string, error)

	// Invite Codes
	CreateInviteCodes(ctx context.Context, codes []InviteCode) ([]InviteCode, error)
	ListInviteCodes(ctx context.Context, limit, offset int) ([]InviteCode, error)
	GetInviteCode(ctx context.Context, id uuid.UUID) (InviteCode, []InviteRedemption, error)
	UpdateInviteCode(ctx context.Context, id uuid.UUID, disabled *bool, maxUses *int, expiresAt *time.Time, note *string) (InviteCode, error)
	DeleteInviteCode(ctx context.Context, id uuid.UUID) error

	// System Settings
	ListSettings(ctx context.Context) (map[string]json.RawMessage, error)
	UpsertSettings(ctx context.Context, updates map[string]json.RawMessage, updatedBy uuid.UUID) error
}

// TicketStore persists short-lived one-time WebSocket handshake tickets (Redis).
type TicketStore interface {
	SaveWSTicket(ctx context.Context, ticket string, session AuthClaims, ttl time.Duration) error
	ConsumeWSTicket(ctx context.Context, ticket string) (AuthClaims, error)
}
