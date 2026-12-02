package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

type adminHandler struct {
	accounts *account.Service
	chat     *chat.Service
	engine   *agent.Engine
	audit    *audit.Service
}

func (h *adminHandler) overview(c *gin.Context) {
	ov, err := h.engine.GetAdminOverview(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, ov)
}

func (h *adminHandler) listTemplates(c *gin.Context) {
	tpls, err := h.chat.ListTemplates(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": tpls})
}

func (h *adminHandler) createTemplate(c *gin.Context) {
	var req chat.AssistantTemplate
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	tpl, err := h.chat.CreateTemplate(c.Request.Context(), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, tpl)
}

func (h *adminHandler) updateTemplate(c *gin.Context) {
	tid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req chat.AssistantTemplate
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	req.ID = tid
	tpl, err := h.chat.UpdateTemplate(c.Request.Context(), req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, tpl)
}

func (h *adminHandler) deleteTemplate(c *gin.Context) {
	tid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.chat.DeleteTemplate(c.Request.Context(), tid); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *adminHandler) listRuns(c *gin.Context) {
	runs, err := h.engine.AdminListRuns(
		c.Request.Context(),
		c.Query("status"),
		queryInt(c, "min_steps", 0),
		queryInt(c, "limit", 50),
		queryInt(c, "offset", 0),
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": runs})
}

func (h *adminHandler) getRunTrace(c *gin.Context) {
	claims := mustClaims(c)
	rid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	trace, err := h.engine.AdminGetRunTrace(c.Request.Context(), rid)
	if err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.run_trace.viewed",
			Severity:     audit.SeverityInfo,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			TargetUserID: trace.Run.UserID.String(),
			AssistantID:  trace.Run.AssistantID.String(),
			ResourceType: "agent_run",
			ResourceID:   rid.String(),
			RequestID:    c.GetHeader("X-Request-Id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
		})
	}
	c.JSON(http.StatusOK, trace)
}

func (h *adminHandler) listToolCalls(c *gin.Context) {
	calls, err := h.engine.AdminListToolCalls(
		c.Request.Context(),
		c.Query("review_decision"),
		queryInt(c, "limit", 50),
		queryInt(c, "offset", 0),
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": calls})
}

func (h *adminHandler) getSettings(c *gin.Context) {
	settings, err := h.accounts.GetSettings(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"settings": settings})
}

func (h *adminHandler) updateSettings(c *gin.Context) {
	claims := mustClaims(c)
	var req map[string]json.RawMessage
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if err := h.accounts.UpdateSettings(c.Request.Context(), claims.UserID, req); err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		keys := make([]string, 0, len(req))
		for k := range req {
			keys = append(keys, k)
		}
		meta, _ := json.Marshal(map[string]any{"updated_keys": keys})
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.settings.updated",
			Severity:     audit.SeverityHigh,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			ResourceType: "system_settings",
			RequestID:    c.GetHeader("X-Request-Id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			Metadata:     meta,
		})
	}
	settings, err := h.accounts.GetSettings(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"settings": settings})
}
