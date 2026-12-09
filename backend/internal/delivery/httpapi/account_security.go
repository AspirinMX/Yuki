package httpapi

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/domain"
)

// ===== End-User MFA, Email Verification, Password Reset, Sessions, OAuth2, Delete =====

func (h *accountHandler) verifyMFA(c *gin.Context) {
	var req struct {
		MFAToken   string `json:"mfa_token"`
		Code       string `json:"code"`
		DeviceID   string `json:"device_id"`
		DeviceName string `json:"device_name"`
		Platform   string `json:"platform"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	res, err := h.svc.VerifyUserMFALogin(c.Request.Context(), req.MFAToken, req.Code, req.DeviceID, req.DeviceName, req.Platform)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *accountHandler) resendVerificationEmail(c *gin.Context) {
	claims := mustClaims(c)
	if err := h.svc.SendEmailVerification(c.Request.Context(), claims.UserID); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) verifyEmail(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	u, err := h.svc.VerifyEmail(c.Request.Context(), claims.UserID, req.Code)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *accountHandler) forgotPassword(c *gin.Context) {
	var req struct {
		Email string `json:"email"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if err := h.svc.ForgotPassword(c.Request.Context(), req.Email); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) resetPassword(c *gin.Context) {
	var req struct {
		Email       string `json:"email"`
		Code        string `json:"code"`
		NewPassword string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if err := h.svc.ResetPassword(c.Request.Context(), req.Email, req.Code, req.NewPassword); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) changePassword(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if err := h.svc.ChangeUserPassword(c.Request.Context(), claims.UserID, claims.SessionID, req.CurrentPassword, req.NewPassword); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) setupTOTP(c *gin.Context) {
	claims := mustClaims(c)
	res, err := h.svc.SetupUserTOTP(c.Request.Context(), claims.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *accountHandler) enableTOTP(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	codes, err := h.svc.EnableUserTOTP(c.Request.Context(), claims.UserID, req.Code)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"recovery_codes": codes})
}

func (h *accountHandler) disableTOTP(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if err := h.svc.DisableUserTOTP(c.Request.Context(), claims.UserID, req.Password, req.Code); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) listSessions(c *gin.Context) {
	claims := mustClaims(c)
	sessions, err := h.svc.ListUserSessions(c.Request.Context(), claims.UserID, claims.SessionID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": sessions})
}

func (h *accountHandler) revokeSession(c *gin.Context) {
	claims := mustClaims(c)
	sid, ok := parseUUIDParam(c, "session_id")
	if !ok {
		return
	}
	if err := h.svc.Logout(c.Request.Context(), sid, claims.UserID); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) revokeOtherSessions(c *gin.Context) {
	claims := mustClaims(c)
	if err := h.svc.RevokeOtherUserSessions(c.Request.Context(), claims.UserID, claims.SessionID); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) deleteMe(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		Password     string `json:"password"`
		TOTPCode     string `json:"totp_code"`
		Confirmation string `json:"confirmation"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if err := h.svc.DeleteUserAccount(c.Request.Context(), claims.UserID, req.Password, req.TOTPCode, req.Confirmation); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ===== OAuth2 (GitHub & LinuxDo) =====

func (h *accountHandler) listOAuthProviders(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"providers": h.svc.EnabledOAuthProviders()})
}

func (h *accountHandler) startOAuth(c *gin.Context) {
	provider := c.Param("provider")
	redirectURI := strings.TrimSpace(c.Query("redirect_uri"))
	authURL, err := h.svc.StartOAuth(provider, redirectURI, "login", nil)
	if err != nil {
		writeError(c, err)
		return
	}
	if c.Query("redirect") == "1" {
		c.Redirect(http.StatusFound, authURL)
		return
	}
	c.JSON(http.StatusOK, gin.H{"authorize_url": authURL})
}

func (h *accountHandler) startBindOAuth(c *gin.Context) {
	claims := mustClaims(c)
	provider := c.Param("provider")
	redirectURI := strings.TrimSpace(c.Query("redirect_uri"))
	uid := claims.UserID
	authURL, err := h.svc.StartOAuth(provider, redirectURI, "bind", &uid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"authorize_url": authURL})
}

func (h *accountHandler) oauthCallback(c *gin.Context) {
	provider := c.Param("provider")
	code := c.Query("code")
	state := c.Query("state")
	if errMsg := strings.TrimSpace(c.Query("error")); errMsg != "" {
		writeError(c, domain.ValidationError("oauth provider denied authorization: %s", errMsg))
		return
	}
	res, err := h.svc.HandleOAuthCallback(c.Request.Context(), provider, code, state)
	if err != nil {
		writeError(c, err)
		return
	}
	if res.RedirectURI != "" {
		if target, parseErr := url.Parse(res.RedirectURI); parseErr == nil {
			q := target.Query()
			q.Set("provider", res.Provider)
			q.Set("mode", res.Mode)
			if res.ExchangeCode != "" {
				q.Set("code", res.ExchangeCode)
			}
			target.RawQuery = q.Encode()
			c.Redirect(http.StatusFound, target.String())
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"mode":     res.Mode,
		"provider": res.Provider,
		"code":     res.ExchangeCode,
	})
}

func (h *accountHandler) exchangeOAuth(c *gin.Context) {
	var req struct {
		Code       string `json:"code"`
		DeviceID   string `json:"device_id"`
		DeviceName string `json:"device_name"`
		Platform   string `json:"platform"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	tokens, err := h.svc.CompleteOAuthExchange(c.Request.Context(), req.Code, req.DeviceID, req.DeviceName, req.Platform)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, tokens)
}

func (h *accountHandler) listOAuthIdentities(c *gin.Context) {
	claims := mustClaims(c)
	items, err := h.svc.ListUserOAuthIdentities(c.Request.Context(), claims.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *accountHandler) unlinkOAuthIdentity(c *gin.Context) {
	claims := mustClaims(c)
	if err := h.svc.UnlinkUserOAuthIdentity(c.Request.Context(), claims.UserID, c.Param("provider")); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ===== Admin MFA, Password Change & Sessions =====

func (h *accountHandler) adminVerifyMFA(c *gin.Context) {
	var req struct {
		MFAToken   string `json:"mfa_token"`
		Code       string `json:"code"`
		DeviceID   string `json:"device_id"`
		DeviceName string `json:"device_name"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	res, err := h.svc.VerifyAdminMFALogin(c.Request.Context(), req.MFAToken, req.Code, req.DeviceID, req.DeviceName, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *accountHandler) adminChangePassword(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if err := h.svc.ChangeAdminPassword(c.Request.Context(), claims.UserID, claims.SessionID, req.CurrentPassword, req.NewPassword); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) adminSetupTOTP(c *gin.Context) {
	claims := mustClaims(c)
	res, err := h.svc.SetupAdminTOTP(c.Request.Context(), claims.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *accountHandler) adminEnableTOTP(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		Code string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	codes, err := h.svc.EnableAdminTOTP(c.Request.Context(), claims.UserID, req.Code)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"recovery_codes": codes})
}

func (h *accountHandler) adminDisableTOTP(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if err := h.svc.DisableAdminTOTP(c.Request.Context(), claims.UserID, req.Password, req.Code); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) adminListSessions(c *gin.Context) {
	claims := mustClaims(c)
	sessions, err := h.svc.ListAdminSessions(c.Request.Context(), claims.UserID, claims.SessionID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": sessions})
}

func (h *accountHandler) adminRevokeSession(c *gin.Context) {
	claims := mustClaims(c)
	sid, ok := parseUUIDParam(c, "session_id")
	if !ok {
		return
	}
	if err := h.svc.AdminLogout(c.Request.Context(), sid, claims.UserID); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
