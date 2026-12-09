package account

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/crypto"
	"github.com/AspirinMX/yuki/pkg/id"
)

const (
	mfaTokenTTL           = 5 * time.Minute
	oauthStateTTL         = 10 * time.Minute
	oauthExchangeTTL      = 5 * time.Minute
	emailVerifyCodeTTL    = 30 * time.Minute
	passwordResetCodeTTL  = 15 * time.Minute
	totpRecoveryCodeCount = 8
)

var nonUsernameCharRe = regexp.MustCompile(`[^a-zA-Z0-9_]+`)

func (s *Service) kek32() []byte {
	src := strings.TrimSpace(s.cfg.EncryptionKey)
	if src == "" {
		src = strings.TrimSpace(s.cfg.JWTSecret)
	}
	return crypto.DeriveKey32(src)
}

func randomSixDigitCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func verificationTokenHash(purpose string, userID uuid.UUID, code string) string {
	clean := strings.TrimSpace(code)
	return crypto.SHA256Hex([]byte(purpose + ":" + userID.String() + ":" + clean))
}

// ===== TOTP Two-Factor Authentication (Users & Admins) =====

func (s *Service) signMFAToken(subjectID uuid.UUID, principal string) (string, error) {
	now := time.Now().UTC()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": subjectID.String(),
		"typ": "mfa_" + principal,
		"iat": now.Unix(),
		"exp": now.Add(mfaTokenTTL).Unix(),
	})
	return tok.SignedString([]byte(s.cfg.JWTSecret))
}

func (s *Service) parseMFAToken(tokenString, expectedPrincipal string) (uuid.UUID, error) {
	tok, err := jwt.Parse(tokenString, func(*jwt.Token) (any, error) {
		return []byte(s.cfg.JWTSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil || !tok.Valid {
		return uuid.Nil, domain.ErrUnauthorized
	}
	claims, ok := tok.Claims.(jwt.MapClaims)
	if !ok {
		return uuid.Nil, domain.ErrUnauthorized
	}
	typ, _ := claims["typ"].(string)
	if typ != "mfa_"+expectedPrincipal {
		return uuid.Nil, domain.ErrUnauthorized
	}
	sub, _ := claims["sub"].(string)
	uid, err := id.Parse(sub)
	if err != nil {
		return uuid.Nil, domain.ErrUnauthorized
	}
	return uid, nil
}

func (s *Service) verifyTOTPOrRecovery(secretEnc []byte, recoveryHashes []string, code string) (valid bool, updatedRecovery []string, consumedRecovery bool) {
	clean := strings.TrimSpace(code)
	if clean == "" || len(secretEnc) == 0 {
		return false, recoveryHashes, false
	}
	secretBytes, err := crypto.DecryptAESGCM(s.kek32(), secretEnc)
	if err != nil {
		return false, recoveryHashes, false
	}
	if crypto.VerifyTOTP(string(secretBytes), clean, time.Now().UTC(), 1) {
		return true, recoveryHashes, false
	}
	// Check one-time backup recovery codes
	candHash := crypto.SHA256Hex([]byte(crypto.NormalizeRecoveryCode(clean)))
	for i, h := range recoveryHashes {
		if h == candHash {
			next := make([]string, 0, len(recoveryHashes)-1)
			next = append(next, recoveryHashes[:i]...)
			next = append(next, recoveryHashes[i+1:]...)
			return true, next, true
		}
	}
	return false, recoveryHashes, false
}

// SetupUserTOTP generates a fresh TOTP secret for an end user (not active until EnableUserTOTP).
func (s *Service) SetupUserTOTP(ctx context.Context, userID uuid.UUID) (TOTPSetupResult, error) {
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return TOTPSetupResult{}, err
	}
	secret, err := crypto.GenerateTOTPSecret()
	if err != nil {
		return TOTPSetupResult{}, err
	}
	enc, err := crypto.EncryptAESGCM(s.kek32(), []byte(secret))
	if err != nil {
		return TOTPSetupResult{}, err
	}
	if err := s.repo.UpdateUserTOTP(ctx, userID, enc, false, nil); err != nil {
		return TOTPSetupResult{}, err
	}
	accountLabel := u.Email
	if accountLabel == "" {
		accountLabel = u.Username
	}
	return TOTPSetupResult{
		Secret:     secret,
		OTPAuthURI: crypto.BuildTOTPURI("Yuki", accountLabel, secret),
	}, nil
}

// EnableUserTOTP confirms the user's authenticator code and activates 2FA, returning one-time recovery codes.
func (s *Service) EnableUserTOTP(ctx context.Context, userID uuid.UUID, code string) ([]string, error) {
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if len(u.TOTPSecretEnc) == 0 {
		return nil, domain.ValidationError("please start TOTP setup first")
	}
	secretBytes, err := crypto.DecryptAESGCM(s.kek32(), u.TOTPSecretEnc)
	if err != nil {
		return nil, err
	}
	if !crypto.VerifyTOTP(string(secretBytes), code, time.Now().UTC(), 1) {
		return nil, domain.ValidationError("invalid TOTP verification code")
	}
	plain, hashes, err := crypto.GenerateRecoveryCodes(totpRecoveryCodeCount)
	if err != nil {
		return nil, err
	}
	if err := s.repo.UpdateUserTOTP(ctx, userID, u.TOTPSecretEnc, true, hashes); err != nil {
		return nil, err
	}
	return plain, nil
}

// DisableUserTOTP disables 2FA after verifying password (when set) and a valid TOTP/recovery code.
func (s *Service) DisableUserTOTP(ctx context.Context, userID uuid.UUID, password, code string) error {
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if !u.TOTPEnabled {
		return nil
	}
	if u.PasswordHash != "" {
		ok, err := crypto.VerifyPassword(password, u.PasswordHash)
		if err != nil || !ok {
			return domain.ErrUnauthorized
		}
	}
	ok, _, _ := s.verifyTOTPOrRecovery(u.TOTPSecretEnc, u.RecoveryHashes, code)
	if !ok {
		return domain.ValidationError("invalid TOTP or recovery code")
	}
	return s.repo.UpdateUserTOTP(ctx, userID, nil, false, nil)
}

// VerifyUserMFALogin completes a 2FA-challenged user login and issues full tokens.
func (s *Service) VerifyUserMFALogin(ctx context.Context, mfaToken, code, deviceID, deviceName, platform string) (AuthTokens, error) {
	uid, err := s.parseMFAToken(mfaToken, PrincipalUser)
	if err != nil {
		return AuthTokens{}, err
	}
	u, err := s.repo.GetUserByID(ctx, uid)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return AuthTokens{}, domain.ErrUnauthorized
		}
		return AuthTokens{}, err
	}
	if u.Status != StatusActive {
		return AuthTokens{}, domain.ErrUserSuspended
	}
	ok, nextRecovery, consumed := s.verifyTOTPOrRecovery(u.TOTPSecretEnc, u.RecoveryHashes, code)
	if !ok {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	if consumed {
		_ = s.repo.UpdateUserTOTP(ctx, u.ID, u.TOTPSecretEnc, true, nextRecovery)
	}
	return s.issueSessionTokens(ctx, u, deviceID, deviceName, platform)
}

// SetupAdminTOTP generates a fresh TOTP secret for an administrator.
func (s *Service) SetupAdminTOTP(ctx context.Context, adminID uuid.UUID) (TOTPSetupResult, error) {
	a, err := s.repo.GetAdminByID(ctx, adminID)
	if err != nil {
		return TOTPSetupResult{}, err
	}
	secret, err := crypto.GenerateTOTPSecret()
	if err != nil {
		return TOTPSetupResult{}, err
	}
	enc, err := crypto.EncryptAESGCM(s.kek32(), []byte(secret))
	if err != nil {
		return TOTPSetupResult{}, err
	}
	if err := s.repo.UpdateAdminTOTP(ctx, adminID, enc, false, nil); err != nil {
		return TOTPSetupResult{}, err
	}
	return TOTPSetupResult{
		Secret:     secret,
		OTPAuthURI: crypto.BuildTOTPURI("Yuki Admin", a.Email, secret),
	}, nil
}

// EnableAdminTOTP verifies and activates administrator 2FA, returning recovery codes.
func (s *Service) EnableAdminTOTP(ctx context.Context, adminID uuid.UUID, code string) ([]string, error) {
	a, err := s.repo.GetAdminByID(ctx, adminID)
	if err != nil {
		return nil, err
	}
	if len(a.TOTPSecretEnc) == 0 {
		return nil, domain.ValidationError("please start TOTP setup first")
	}
	secretBytes, err := crypto.DecryptAESGCM(s.kek32(), a.TOTPSecretEnc)
	if err != nil {
		return nil, err
	}
	if !crypto.VerifyTOTP(string(secretBytes), code, time.Now().UTC(), 1) {
		return nil, domain.ValidationError("invalid TOTP verification code")
	}
	plain, hashes, err := crypto.GenerateRecoveryCodes(totpRecoveryCodeCount)
	if err != nil {
		return nil, err
	}
	if err := s.repo.UpdateAdminTOTP(ctx, adminID, a.TOTPSecretEnc, true, hashes); err != nil {
		return nil, err
	}
	return plain, nil
}

// DisableAdminTOTP disables administrator 2FA after verifying password and TOTP/recovery code.
func (s *Service) DisableAdminTOTP(ctx context.Context, adminID uuid.UUID, password, code string) error {
	a, err := s.repo.GetAdminByID(ctx, adminID)
	if err != nil {
		return err
	}
	if !a.TOTPEnabled {
		return nil
	}
	ok, err := crypto.VerifyPassword(password, a.PasswordHash)
	if err != nil || !ok {
		return domain.ErrUnauthorized
	}
	valid, _, _ := s.verifyTOTPOrRecovery(a.TOTPSecretEnc, a.RecoveryHashes, code)
	if !valid {
		return domain.ValidationError("invalid TOTP or recovery code")
	}
	return s.repo.UpdateAdminTOTP(ctx, adminID, nil, false, nil)
}

// VerifyAdminMFALogin completes a 2FA-challenged admin login.
func (s *Service) VerifyAdminMFALogin(ctx context.Context, mfaToken, code, deviceID, deviceName, ipAddress, userAgent string) (AdminAuthTokens, error) {
	aid, err := s.parseMFAToken(mfaToken, PrincipalAdmin)
	if err != nil {
		return AdminAuthTokens{}, err
	}
	a, err := s.repo.GetAdminByID(ctx, aid)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return AdminAuthTokens{}, domain.ErrUnauthorized
		}
		return AdminAuthTokens{}, err
	}
	if a.Status != StatusActive {
		return AdminAuthTokens{}, domain.ErrUserSuspended
	}
	ok, nextRecovery, consumed := s.verifyTOTPOrRecovery(a.TOTPSecretEnc, a.RecoveryHashes, code)
	if !ok {
		return AdminAuthTokens{}, domain.ErrUnauthorized
	}
	if consumed {
		_ = s.repo.UpdateAdminTOTP(ctx, a.ID, a.TOTPSecretEnc, true, nextRecovery)
	}
	return s.issueAdminSessionTokens(ctx, a, deviceID, deviceName, ipAddress, userAgent)
}

// ===== Email Verification & Password Lifecycle =====

// SendEmailVerification generates a 6-digit verification code and sends it to the user's email.
func (s *Service) SendEmailVerification(ctx context.Context, userID uuid.UUID) error {
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if u.EmailVerified {
		return nil
	}
	code, err := randomSixDigitCode()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := s.repo.CreateVerificationToken(ctx, VerificationToken{
		ID:        id.New(),
		UserID:    u.ID,
		Purpose:   TokenPurposeEmailVerify,
		TokenHash: verificationTokenHash(TokenPurposeEmailVerify, u.ID, code),
		ExpiresAt: now.Add(emailVerifyCodeTTL),
		CreatedAt: now,
	}); err != nil {
		return err
	}
	if s.mailer != nil {
		return s.mailer.SendVerificationEmail(ctx, u.Email, u.Username, code)
	}
	return nil
}

// VerifyEmail confirms a 6-digit email verification code for the authenticated user.
func (s *Service) VerifyEmail(ctx context.Context, userID uuid.UUID, code string) (User, error) {
	if strings.TrimSpace(code) == "" {
		return User{}, domain.ValidationError("verification code is required")
	}
	now := time.Now().UTC()
	hash := verificationTokenHash(TokenPurposeEmailVerify, userID, code)
	if err := s.repo.ConsumeVerificationToken(ctx, userID, TokenPurposeEmailVerify, hash, now); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return User{}, domain.ValidationError("invalid or expired verification code")
		}
		return User{}, err
	}
	return s.repo.MarkUserEmailVerified(ctx, userID, now)
}

// ForgotPassword dispatches a 6-digit password reset code if the email belongs to an active user.
// Always returns nil when the email does not exist to prevent account enumeration.
func (s *Service) ForgotPassword(ctx context.Context, email string) error {
	clean := strings.ToLower(strings.TrimSpace(email))
	if clean == "" || !strings.Contains(clean, "@") {
		return domain.ValidationError("valid email is required")
	}
	u, err := s.repo.GetUserByEmailOrUsername(ctx, clean)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil
		}
		return err
	}
	if u.Status != StatusActive {
		return nil
	}
	code, err := randomSixDigitCode()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := s.repo.CreateVerificationToken(ctx, VerificationToken{
		ID:        id.New(),
		UserID:    u.ID,
		Purpose:   TokenPurposePasswordReset,
		TokenHash: verificationTokenHash(TokenPurposePasswordReset, u.ID, code),
		ExpiresAt: now.Add(passwordResetCodeTTL),
		CreatedAt: now,
	}); err != nil {
		return err
	}
	if s.mailer != nil {
		return s.mailer.SendPasswordResetEmail(ctx, u.Email, u.Username, code)
	}
	return nil
}

// ResetPassword validates the email + reset code, sets a new Argon2id password, and revokes all user sessions.
func (s *Service) ResetPassword(ctx context.Context, email, code, newPassword string) error {
	cleanEmail := strings.ToLower(strings.TrimSpace(email))
	if cleanEmail == "" || strings.TrimSpace(code) == "" {
		return domain.ValidationError("email and reset code are required")
	}
	if len(newPassword) < 6 {
		return domain.ValidationError("password must be at least 6 characters")
	}
	u, err := s.repo.GetUserByEmailOrUsername(ctx, cleanEmail)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ValidationError("invalid or expired reset code")
		}
		return err
	}
	now := time.Now().UTC()
	hash := verificationTokenHash(TokenPurposePasswordReset, u.ID, code)
	if err := s.repo.ConsumeVerificationToken(ctx, u.ID, TokenPurposePasswordReset, hash, now); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.ValidationError("invalid or expired reset code")
		}
		return err
	}
	newHash, err := crypto.HashPassword(newPassword)
	if err != nil {
		return domain.ValidationError("%v", err)
	}
	if err := s.repo.UpdateUserPassword(ctx, u.ID, newHash); err != nil {
		return err
	}
	return s.repo.RevokeAllUserSessions(ctx, u.ID, nil)
}

// ChangeUserPassword updates the authenticated user's password and revokes all other device sessions.
func (s *Service) ChangeUserPassword(ctx context.Context, userID, currentSessionID uuid.UUID, currentPassword, newPassword string) error {
	if len(newPassword) < 6 {
		return domain.ValidationError("password must be at least 6 characters")
	}
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if u.PasswordHash != "" {
		ok, err := crypto.VerifyPassword(currentPassword, u.PasswordHash)
		if err != nil || !ok {
			return domain.ErrUnauthorized
		}
	}
	newHash, err := crypto.HashPassword(newPassword)
	if err != nil {
		return domain.ValidationError("%v", err)
	}
	if err := s.repo.UpdateUserPassword(ctx, userID, newHash); err != nil {
		return err
	}
	return s.repo.RevokeAllUserSessions(ctx, userID, &currentSessionID)
}

// ChangeAdminPassword updates the authenticated administrator's password and revokes all other admin sessions.
func (s *Service) ChangeAdminPassword(ctx context.Context, adminID, currentSessionID uuid.UUID, currentPassword, newPassword string) error {
	if len(newPassword) < 8 {
		return domain.ValidationError("admin password must be at least 8 characters")
	}
	a, err := s.repo.GetAdminByID(ctx, adminID)
	if err != nil {
		return err
	}
	ok, err := crypto.VerifyPassword(currentPassword, a.PasswordHash)
	if err != nil || !ok {
		return domain.ErrUnauthorized
	}
	newHash, err := crypto.HashPassword(newPassword)
	if err != nil {
		return domain.ValidationError("%v", err)
	}
	if err := s.repo.UpdateAdminPassword(ctx, adminID, newHash); err != nil {
		return err
	}
	return s.repo.RevokeAllAdminSessions(ctx, adminID, &currentSessionID)
}

// ===== Multi-Device Session Management & Remote Kick =====

func (s *Service) ListUserSessions(ctx context.Context, userID, currentSessionID uuid.UUID) ([]Session, error) {
	sessions, err := s.repo.ListActiveUserSessions(ctx, userID)
	if err != nil {
		return nil, err
	}
	for i := range sessions {
		if sessions[i].ID == currentSessionID {
			sessions[i].IsCurrent = true
		}
	}
	return sessions, nil
}

func (s *Service) RevokeOtherUserSessions(ctx context.Context, userID, currentSessionID uuid.UUID) error {
	return s.repo.RevokeAllUserSessions(ctx, userID, &currentSessionID)
}

func (s *Service) ListAdminSessions(ctx context.Context, adminID, currentSessionID uuid.UUID) ([]AdminSession, error) {
	sessions, err := s.repo.ListActiveAdminSessions(ctx, adminID)
	if err != nil {
		return nil, err
	}
	for i := range sessions {
		if sessions[i].ID == currentSessionID {
			sessions[i].IsCurrent = true
		}
	}
	return sessions, nil
}

// ===== Account Deletion (App Store / Play Store required) =====

// DeleteUserAccount verifies user credentials and permanently deactivates & anonymizes the account.
func (s *Service) DeleteUserAccount(ctx context.Context, userID uuid.UUID, password, totpCode, confirmation string) error {
	if strings.TrimSpace(confirmation) != "DELETE" {
		return domain.ValidationError("confirmation must equal DELETE")
	}
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	if u.PasswordHash != "" {
		ok, err := crypto.VerifyPassword(password, u.PasswordHash)
		if err != nil || !ok {
			return domain.ErrUnauthorized
		}
	} else if u.TOTPEnabled {
		ok, _, _ := s.verifyTOTPOrRecovery(u.TOTPSecretEnc, u.RecoveryHashes, totpCode)
		if !ok {
			return domain.ErrUnauthorized
		}
	}
	now := time.Now().UTC()
	shortID := strings.ReplaceAll(userID.String(), "-", "")[:12]
	anonEmail := fmt.Sprintf("deleted-%s@deleted.invalid", userID.String())
	anonUsername := fmt.Sprintf("deleted_%s", shortID)
	if err := s.repo.SoftDeleteUser(ctx, userID, anonEmail, anonUsername, now); err != nil {
		return err
	}
	return s.repo.RevokeAllUserSessions(ctx, userID, nil)
}

// ===== OAuth2 Login & Identity Linking (GitHub & LinuxDo) =====

// EnabledOAuthProviders returns the list of configured OAuth2 providers (e.g. ["github", "linuxdo"]).
func (s *Service) EnabledOAuthProviders() []string {
	if s.oauth == nil {
		return []string{}
	}
	return s.oauth.EnabledProviders()
}

// StartOAuth generates a signed state JWT and returns the provider's authorization URL.
func (s *Service) StartOAuth(provider, redirectURI, mode string, bindUserID *uuid.UUID) (string, error) {
	if s.oauth == nil {
		return "", domain.ValidationError("OAuth login is not configured")
	}
	p := strings.ToLower(strings.TrimSpace(provider))
	if p != OAuthProviderGitHub && p != OAuthProviderLinuxDo {
		return "", domain.ValidationError("unsupported oauth provider %q", provider)
	}
	if mode == "" {
		mode = "login"
	}
	if mode != "login" && mode != "bind" {
		return "", domain.ValidationError("invalid oauth mode")
	}
	if mode == "bind" && bindUserID == nil {
		return "", domain.ErrUnauthorized
	}
	nonce, err := crypto.RandomToken(12)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	claims := jwt.MapClaims{
		"typ":      "oauth_state",
		"provider": p,
		"mode":     mode,
		"redir":    strings.TrimSpace(redirectURI),
		"nonce":    nonce,
		"iat":      now.Unix(),
		"exp":      now.Add(oauthStateTTL).Unix(),
	}
	if bindUserID != nil {
		claims["uid"] = bindUserID.String()
	}
	state, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(s.cfg.JWTSecret))
	if err != nil {
		return "", err
	}
	return s.oauth.AuthorizeURL(p, state)
}

// OAuthCallbackResult is produced after verifying the provider callback.
type OAuthCallbackResult struct {
	Mode         string
	Provider     string
	RedirectURI  string
	ExchangeCode string
}

// HandleOAuthCallback validates the signed state, exchanges the provider code, resolves/creates the user,
// and returns a short-lived signed exchange token for the client app.
func (s *Service) HandleOAuthCallback(ctx context.Context, provider, code, state string) (OAuthCallbackResult, error) {
	if s.oauth == nil {
		return OAuthCallbackResult{}, domain.ValidationError("OAuth login is not configured")
	}
	p := strings.ToLower(strings.TrimSpace(provider))
	tok, err := jwt.Parse(state, func(*jwt.Token) (any, error) {
		return []byte(s.cfg.JWTSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil || !tok.Valid {
		return OAuthCallbackResult{}, domain.ErrUnauthorized
	}
	claims, ok := tok.Claims.(jwt.MapClaims)
	if !ok || claims["typ"] != "oauth_state" || claims["provider"] != p {
		return OAuthCallbackResult{}, domain.ErrUnauthorized
	}
	mode, _ := claims["mode"].(string)
	redir, _ := claims["redir"].(string)

	info, err := s.oauth.ExchangeCode(ctx, p, strings.TrimSpace(code))
	if err != nil {
		return OAuthCallbackResult{}, fmt.Errorf("oauth exchange failed: %w", err)
	}
	if strings.TrimSpace(info.ProviderUserID) == "" {
		return OAuthCallbackResult{}, domain.ValidationError("oauth provider returned empty user id")
	}

	now := time.Now().UTC()
	if mode == "bind" {
		uidStr, _ := claims["uid"].(string)
		uid, parseErr := id.Parse(uidStr)
		if parseErr != nil {
			return OAuthCallbackResult{}, domain.ErrUnauthorized
		}
		// Prevent stealing an identity already linked to another user.
		if existing, lookupErr := s.repo.GetUserByOAuth(ctx, p, info.ProviderUserID); lookupErr == nil && existing.ID != uid {
			return OAuthCallbackResult{}, domain.ErrConflict
		}
		if err := s.repo.UpsertOAuthIdentity(ctx, OAuthIdentity{
			ID:               id.New(),
			UserID:           uid,
			Provider:         p,
			ProviderUserID:   info.ProviderUserID,
			ProviderUsername: info.Username,
			ProviderEmail:    info.Email,
			AvatarURL:        info.AvatarURL,
			CreatedAt:        now,
			UpdatedAt:        now,
		}); err != nil {
			return OAuthCallbackResult{}, err
		}
		return OAuthCallbackResult{Mode: "bind", Provider: p, RedirectURI: redir}, nil
	}

	// Login mode: lookup by (provider, provider_user_id), then by verified email, else create user.
	user, err := s.repo.GetUserByOAuth(ctx, p, info.ProviderUserID)
	if errors.Is(err, domain.ErrNotFound) {
		if info.Email != "" {
			if byEmail, emailErr := s.repo.GetUserByEmailOrUsername(ctx, strings.ToLower(info.Email)); emailErr == nil {
				user = byEmail
				err = nil
			}
		}
	}
	if errors.Is(err, domain.ErrNotFound) {
		user, err = s.createOAuthUser(ctx, info, now)
	}
	if err != nil {
		return OAuthCallbackResult{}, err
	}
	if user.Status != StatusActive {
		return OAuthCallbackResult{}, domain.ErrUserSuspended
	}
	if err := s.repo.UpsertOAuthIdentity(ctx, OAuthIdentity{
		ID:               id.New(),
		UserID:           user.ID,
		Provider:         p,
		ProviderUserID:   info.ProviderUserID,
		ProviderUsername: info.Username,
		ProviderEmail:    info.Email,
		AvatarURL:        info.AvatarURL,
		CreatedAt:        now,
		UpdatedAt:        now,
	}); err != nil {
		return OAuthCallbackResult{}, err
	}

	exchangeJWT, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"typ":      "oauth_exchange",
		"sub":      user.ID.String(),
		"provider": p,
		"iat":      now.Unix(),
		"exp":      now.Add(oauthExchangeTTL).Unix(),
	}).SignedString([]byte(s.cfg.JWTSecret))
	if err != nil {
		return OAuthCallbackResult{}, err
	}
	return OAuthCallbackResult{
		Mode:         "login",
		Provider:     p,
		RedirectURI:  redir,
		ExchangeCode: exchangeJWT,
	}, nil
}

func (s *Service) createOAuthUser(ctx context.Context, info OAuthUserInfo, now time.Time) (User, error) {
	baseName := nonUsernameCharRe.ReplaceAllString(strings.ToLower(info.Username), "_")
	baseName = strings.Trim(baseName, "_")
	if len(baseName) < 2 {
		baseName = info.Provider + "_user"
	}
	if len(baseName) > 48 {
		baseName = baseName[:48]
	}
	email := strings.ToLower(strings.TrimSpace(info.Email))
	if email == "" {
		email = fmt.Sprintf("%s_%s@users.noreply.yuki.local", info.Provider, info.ProviderUserID)
	}
	displayName := strings.TrimSpace(info.DisplayName)
	if displayName == "" {
		displayName = info.Username
	}
	if displayName == "" {
		displayName = baseName
	}

	verifiedAt := now
	for attempt := 0; attempt < 5; attempt++ {
		candUsername := baseName
		if attempt > 0 {
			suffix, _ := crypto.RandomToken(3)
			candUsername = fmt.Sprintf("%s_%s", baseName, strings.ToLower(suffix[:4]))
		}
		u := User{
			ID:              id.New(),
			Email:           email,
			Username:        candUsername,
			PasswordHash:    "",
			DisplayName:     displayName,
			Status:          StatusActive,
			EmailVerified:   true,
			EmailVerifiedAt: &verifiedAt,
			Settings: UserSettings{
				Timezone: "Asia/Shanghai",
				Locale:   "zh-CN",
			},
			CreatedAt: now,
			UpdatedAt: now,
		}
		created, err := s.repo.CreateUser(ctx, u)
		if err == nil {
			_, _ = s.repo.MarkUserEmailVerified(ctx, created.ID, verifiedAt)
			created.EmailVerified = true
			created.EmailVerifiedAt = &verifiedAt
			return created, nil
		}
		if !errors.Is(err, domain.ErrConflict) {
			return User{}, err
		}
	}
	return User{}, domain.ErrConflict
}

// CompleteOAuthExchange consumes the short-lived exchange token and issues AuthTokens (or MFA challenge).
func (s *Service) CompleteOAuthExchange(ctx context.Context, exchangeCode, deviceID, deviceName, platform string) (AuthTokens, error) {
	tok, err := jwt.Parse(strings.TrimSpace(exchangeCode), func(*jwt.Token) (any, error) {
		return []byte(s.cfg.JWTSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil || !tok.Valid {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	claims, ok := tok.Claims.(jwt.MapClaims)
	if !ok || claims["typ"] != "oauth_exchange" {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	sub, _ := claims["sub"].(string)
	uid, err := id.Parse(sub)
	if err != nil {
		return AuthTokens{}, domain.ErrUnauthorized
	}
	u, err := s.repo.GetUserByID(ctx, uid)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return AuthTokens{}, domain.ErrUnauthorized
		}
		return AuthTokens{}, err
	}
	if u.Status != StatusActive {
		return AuthTokens{}, domain.ErrUserSuspended
	}
	if u.TOTPEnabled {
		mfaToken, err := s.signMFAToken(u.ID, PrincipalUser)
		if err != nil {
			return AuthTokens{}, err
		}
		return AuthTokens{User: u, MFARequired: true, MFAToken: mfaToken}, nil
	}
	return s.issueSessionTokens(ctx, u, deviceID, deviceName, platform)
}

func (s *Service) ListUserOAuthIdentities(ctx context.Context, userID uuid.UUID) ([]OAuthIdentity, error) {
	return s.repo.ListOAuthIdentities(ctx, userID)
}

func (s *Service) UnlinkUserOAuthIdentity(ctx context.Context, userID uuid.UUID, provider string) error {
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return err
	}
	idents, err := s.repo.ListOAuthIdentities(ctx, userID)
	if err != nil {
		return err
	}
	if u.PasswordHash == "" && len(idents) <= 1 {
		return domain.ValidationError("cannot unlink your only login method; set a password first")
	}
	return s.repo.DeleteOAuthIdentity(ctx, userID, strings.ToLower(strings.TrimSpace(provider)))
}
