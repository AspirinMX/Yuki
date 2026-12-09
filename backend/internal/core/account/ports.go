package account

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Repository abstracts PostgreSQL persistence for isolated user accounts,
// isolated admin accounts, their respective sessions, and system settings.
type Repository interface {
	// End-User Accounts
	CreateUser(ctx context.Context, user User) (User, error)
	GetUserByID(ctx context.Context, id uuid.UUID) (User, error)
	GetUserByEmailOrUsername(ctx context.Context, identifier string) (User, error)
	UpdateUserProfile(ctx context.Context, userID uuid.UUID, displayName *string, avatarAssetID *uuid.UUID, settings *UserSettings) (User, error)
	ListUsers(ctx context.Context, query string, limit, offset int) ([]User, int, error)
	AdminUpdateUserStatus(ctx context.Context, userID uuid.UUID, status string) (User, error)
	GetOrInitLocalDBKey(ctx context.Context, userID uuid.UUID, candidateEnc []byte) ([]byte, error)

	// End-User Sessions & Push Tokens
	CreateSession(ctx context.Context, session Session) error
	GetSessionUserState(ctx context.Context, userID, sessionID uuid.UUID) (status string, err error)
	GetSessionByRefreshHash(ctx context.Context, hash string) (Session, error)
	RotateSessionRefresh(ctx context.Context, sessionID uuid.UUID, oldHash, newHash string, newExpiresAt time.Time) error
	RevokeSession(ctx context.Context, sessionID, userID uuid.UUID) error
	UpsertDevicePushToken(ctx context.Context, userID uuid.UUID, deviceID, pushToken string) error
	ListActivePushTokens(ctx context.Context, userID uuid.UUID) ([]string, error)

	// Isolated Admin Accounts & Admin Sessions
	CreateAdmin(ctx context.Context, admin Admin) (Admin, error)
	GetAdminByID(ctx context.Context, id uuid.UUID) (Admin, error)
	GetAdminByEmailOrUsername(ctx context.Context, identifier string) (Admin, error)
	ListAdmins(ctx context.Context, query string, limit, offset int) ([]Admin, int, error)
	UpdateAdmin(ctx context.Context, adminID uuid.UUID, displayName, role, status *string) (Admin, error)
	CreateAdminSession(ctx context.Context, session AdminSession) error
	GetAdminSessionState(ctx context.Context, adminID, sessionID uuid.UUID) (role, status string, err error)
	GetAdminSessionByRefreshHash(ctx context.Context, hash string) (AdminSession, error)
	RotateAdminSessionRefresh(ctx context.Context, sessionID uuid.UUID, oldHash, newHash string, newExpiresAt time.Time) error
	RevokeAdminSession(ctx context.Context, sessionID, adminID uuid.UUID) error

	// System Settings
	ListSettings(ctx context.Context) (map[string]json.RawMessage, error)
	UpsertSettings(ctx context.Context, updates map[string]json.RawMessage, updatedBy uuid.UUID) error
}

// TicketStore persists short-lived one-time WebSocket handshake tickets (Redis).
type TicketStore interface {
	SaveWSTicket(ctx context.Context, ticket string, session AuthClaims, ttl time.Duration) error
	ConsumeWSTicket(ctx context.Context, ticket string) (AuthClaims, error)
}
