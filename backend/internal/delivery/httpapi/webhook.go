package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/webhook"
	"github.com/AspirinMX/yuki/pkg/crypto"
)

type webhookHandler struct {
	svc   *webhook.Service
	audit *audit.Service
	rl    *RateLimiter
}

// sensitiveHeaders are stripped before passing HTTP headers to the agent.
var sensitiveWebhookHeaders = map[string]struct{}{
	"authorization":       {},
	"proxy-authorization": {},
	"cookie":              {},
	"set-cookie":          {},
	"x-api-key":           {},
	"x-auth-token":        {},
}

func extractSafeWebhookHeaders(h http.Header) map[string]string {
	out := make(map[string]string)
	for k, vals := range h {
		lower := strings.ToLower(strings.TrimSpace(k))
		if _, blocked := sensitiveWebhookHeaders[lower]; blocked {
			continue
		}
		if len(vals) == 0 {
			continue
		}
		// Keep event/source headers and standard metadata headers without overwhelming the prompt.
		switch {
		case lower == "user-agent",
			lower == "x-request-id",
			lower == "x-correlation-id",
			strings.HasPrefix(lower, "x-github-"),
			strings.HasPrefix(lower, "x-gitlab-"),
			strings.HasPrefix(lower, "x-webhook-"),
			strings.HasPrefix(lower, "x-event"),
			strings.HasPrefix(lower, "x-hook-"),
			strings.HasPrefix(lower, "x-stripe-"),
			strings.HasPrefix(lower, "x-slack-"),
			strings.HasPrefix(lower, "x-linear-"),
			strings.HasPrefix(lower, "x-sentry-"),
			strings.HasPrefix(lower, "x-signature"),
			strings.HasPrefix(lower, "x-hub-signature"):
			v := strings.TrimSpace(strings.Join(vals, ", "))
			if v != "" {
				out[k] = v
			}
		}
	}
	return out
}

// inbound accepts ANY HTTP payload without schema validation and forwards it directly to the agent.
func (h *webhookHandler) inbound(c *gin.Context) {
	token := strings.TrimSpace(c.Param("token"))
	if token == "" {
		writeError(c, domain.ErrNotFound)
		return
	}

	// Per-token rate limit to protect the target assistant loop from webhook floods.
	if h.rl != nil {
		key := "rl:webhook_in_tok:" + crypto.SHA256Hex([]byte(token))[:16]
		allowed, _, retryAfter := h.rl.allow(c.Request.Context(), key, 30, time.Minute)
		if !allowed {
			c.Header("Retry-After", "60")
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error":               "webhook rate limit exceeded",
				"code":                "rate_limited",
				"retry_after_seconds": int(retryAfter.Seconds()) + 1,
			})
			return
		}
	}

	var body []byte
	truncated := false
	if c.Request.Body != nil {
		raw, err := io.ReadAll(io.LimitReader(c.Request.Body, webhook.MaxInboundBodyBytes+1))
		if err != nil {
			writeError(c, domain.ValidationError("failed to read request body"))
			return
		}
		if len(raw) > webhook.MaxInboundBodyBytes {
			body = raw[:webhook.MaxInboundBodyBytes]
			truncated = true
		} else {
			body = raw
		}
	}

	res, err := h.svc.HandleInbound(c.Request.Context(), token, webhook.InboundRequest{
		Method:        c.Request.Method,
		ContentType:   c.GetHeader("Content-Type"),
		Query:         c.Request.URL.RawQuery,
		Headers:       extractSafeWebhookHeaders(c.Request.Header),
		Body:          body,
		BodyTruncated: truncated,
		RemoteIP:      c.ClientIP(),
	})
	if err != nil {
		writeError(c, err)
		return
	}

	c.JSON(http.StatusAccepted, gin.H{
		"ok":         true,
		"accepted":   res.Accepted,
		"event_id":   res.EventID,
		"webhook_id": res.WebhookID,
	})
}

func (h *webhookHandler) listByAssistant(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	items, err := h.svc.ListByAssistant(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *webhookHandler) create(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req webhook.CreateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	created, err := h.svc.Create(c.Request.Context(), claims.UserID, aid, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, created)
}

func (h *webhookHandler) update(c *gin.Context) {
	claims := mustClaims(c)
	wid, ok := parseUUIDParam(c, "webhook_id")
	if !ok {
		return
	}
	var req webhook.UpdateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	updated, err := h.svc.Update(c.Request.Context(), claims.UserID, wid, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (h *webhookHandler) rotate(c *gin.Context) {
	claims := mustClaims(c)
	wid, ok := parseUUIDParam(c, "webhook_id")
	if !ok {
		return
	}
	updated, err := h.svc.RotateToken(c.Request.Context(), claims.UserID, wid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (h *webhookHandler) delete(c *gin.Context) {
	claims := mustClaims(c)
	wid, ok := parseUUIDParam(c, "webhook_id")
	if !ok {
		return
	}
	if err := h.svc.Delete(c.Request.Context(), claims.UserID, wid); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *webhookHandler) adminList(c *gin.Context) {
	items, total, err := h.svc.AdminList(c.Request.Context(), webhook.AdminListFilter{
		Query:  c.Query("q"),
		Status: c.Query("status"),
		Limit:  queryInt(c, "limit", 50),
		Offset: queryInt(c, "offset", 0),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

func (h *webhookHandler) adminUpdate(c *gin.Context) {
	claims := mustClaims(c)
	wid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		DisabledByAdmin *bool `json:"disabled_by_admin"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if req.DisabledByAdmin == nil {
		writeError(c, domain.ValidationError("disabled_by_admin is required"))
		return
	}
	updated, err := h.svc.AdminSetDisabled(c.Request.Context(), wid, *req.DisabledByAdmin)
	if err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		meta, _ := json.Marshal(map[string]any{
			"webhook_name":      updated.Name,
			"disabled_by_admin": updated.DisabledByAdmin,
		})
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.webhook.updated",
			Severity:     audit.SeverityWarn,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			TargetUserID: updated.UserID.String(),
			AssistantID:  updated.AssistantID.String(),
			ResourceType: "assistant_webhook",
			ResourceID:   updated.ID.String(),
			RequestID:    c.GetString("request_id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			Metadata:     meta,
		})
	}
	c.JSON(http.StatusOK, updated)
}

func (h *webhookHandler) adminDelete(c *gin.Context) {
	claims := mustClaims(c)
	wid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	deleted, err := h.svc.AdminDelete(c.Request.Context(), wid)
	if err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		meta, _ := json.Marshal(map[string]any{
			"webhook_name": deleted.Name,
		})
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.webhook.deleted",
			Severity:     audit.SeverityWarn,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			TargetUserID: deleted.UserID.String(),
			AssistantID:  deleted.AssistantID.String(),
			ResourceType: "assistant_webhook",
			ResourceID:   deleted.ID.String(),
			RequestID:    c.GetString("request_id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			Metadata:     meta,
		})
	}
	c.Status(http.StatusNoContent)
}
