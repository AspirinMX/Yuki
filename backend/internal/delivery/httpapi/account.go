package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/proactive"
)

type accountHandler struct {
	svc   *account.Service
	audit *audit.Service
}

func (h *accountHandler) register(c *gin.Context) {
	var req account.RegisterInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	res, err := h.svc.Register(c.Request.Context(), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

func (h *accountHandler) login(c *gin.Context) {
	var req account.LoginInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	res, err := h.svc.Login(c.Request.Context(), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *accountHandler) refresh(c *gin.Context) {
	var req struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	res, err := h.svc.Refresh(c.Request.Context(), req.RefreshToken)
	switch {
	case err == nil:
		c.JSON(http.StatusOK, res)
	case errors.Is(err, domain.ErrUnauthorized), errors.Is(err, domain.ErrUserSuspended):
		writeError(c, err)
	default:
		slog.ErrorContext(c.Request.Context(), "refresh session failed", "error", err)
		writeError(c, errors.New("unable to refresh session"))
	}
}

func (h *accountHandler) logout(c *gin.Context) {
	claims := mustClaims(c)
	if err := h.svc.Logout(c.Request.Context(), claims.SessionID, claims.UserID); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) issueWSTicket(c *gin.Context) {
	claims := mustClaims(c)
	ticket, exp, err := h.svc.IssueWSTicket(c.Request.Context(), claims)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ticket":     ticket,
		"expires_at": exp,
	})
}

func (h *accountHandler) getMe(c *gin.Context) {
	claims := mustClaims(c)
	u, err := h.svc.GetMe(c.Request.Context(), claims.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *accountHandler) updateMe(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		DisplayName   *string               `json:"display_name"`
		AvatarAssetID *uuid.UUID            `json:"avatar_asset_id"`
		Settings      *account.UserSettings `json:"settings"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	u, err := h.svc.UpdateMe(c.Request.Context(), claims.UserID, req.DisplayName, req.AvatarAssetID, req.Settings)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *accountHandler) listInterests(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"items": proactive.InterestCatalog()})
}

func (h *accountHandler) upsertPushToken(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		PushToken string `json:"push_token"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if err := h.svc.UpsertPushToken(c.Request.Context(), claims.UserID, c.Param("device_id"), req.PushToken); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) adminListInvites(c *gin.Context) {
	codes, err := h.svc.ListInviteCodes(c.Request.Context(), queryInt(c, "limit", 50), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": codes})
}

func (h *accountHandler) adminCreateInvites(c *gin.Context) {
	claims := mustClaims(c)
	var req account.CreateInviteCodesInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	codes, err := h.svc.CreateInviteCodes(c.Request.Context(), claims.UserID, req)
	if err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		meta, _ := json.Marshal(map[string]any{"count": len(codes), "note": req.Note, "max_uses": req.MaxUses})
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.invite.created",
			Severity:     audit.SeverityInfo,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			ResourceType: "invite_code",
			RequestID:    c.GetHeader("X-Request-Id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			Metadata:     meta,
		})
	}
	c.JSON(http.StatusCreated, gin.H{"items": codes})
}

func (h *accountHandler) adminGetInvite(c *gin.Context) {
	codeID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	code, redemptions, err := h.svc.GetInviteCode(c.Request.Context(), codeID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"invite_code": code,
		"redemptions": redemptions,
	})
}

func (h *accountHandler) adminUpdateInvite(c *gin.Context) {
	codeID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		Disabled  *bool      `json:"disabled"`
		MaxUses   *int       `json:"max_uses"`
		ExpiresAt *time.Time `json:"expires_at"`
		Note      *string    `json:"note"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	updated, err := h.svc.UpdateInviteCode(c.Request.Context(), codeID, req.Disabled, req.MaxUses, req.ExpiresAt, req.Note)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (h *accountHandler) adminDeleteInvite(c *gin.Context) {
	codeID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.svc.DeleteInviteCode(c.Request.Context(), codeID); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *accountHandler) adminListUsers(c *gin.Context) {
	users, total, err := h.svc.ListUsers(c.Request.Context(), c.Query("q"), queryInt(c, "limit", 50), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items": users,
		"total": total,
	})
}

func (h *accountHandler) adminUpdateUser(c *gin.Context) {
	claims := mustClaims(c)
	uid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		Role   *string `json:"role"`
		Status *string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	updated, err := h.svc.AdminUpdateUser(c.Request.Context(), uid, req.Role, req.Status)
	if err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		meta, _ := json.Marshal(map[string]any{"role": req.Role, "status": req.Status})
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.user.updated",
			Severity:     audit.SeverityHigh,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			TargetUserID: uid.String(),
			ResourceType: "user",
			ResourceID:   uid.String(),
			RequestID:    c.GetHeader("X-Request-Id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			Metadata:     meta,
		})
	}
	c.JSON(http.StatusOK, updated)
}
