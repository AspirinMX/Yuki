package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/provider"
)

type providerHandler struct {
	svc   *provider.Service
	audit *audit.Service
}

// listPublicModels serves GET /api/v1/models for authenticated users (enabled chat models only, no secrets).
func (h *providerHandler) listPublicModels(c *gin.Context) {
	items, err := h.svc.ListPublicChatModels(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *providerHandler) adminListProviders(c *gin.Context) {
	items, err := h.svc.ListProviders(c.Request.Context(), c.Query("category"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *providerHandler) adminCreateProvider(c *gin.Context) {
	claims := mustClaims(c)
	var req provider.CreateProviderInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	created, err := h.svc.CreateProvider(c.Request.Context(), req)
	if err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		meta, _ := json.Marshal(map[string]any{
			"name":        created.Name,
			"category":    created.Category,
			"driver":      created.Driver,
			"base_url":    created.BaseURL,
			"has_api_key": created.HasAPIKey,
			"is_default":  created.IsDefault,
			"enabled":     created.Enabled,
		})
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.provider.created",
			Severity:     audit.SeverityHigh,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			ResourceType: "provider",
			ResourceID:   created.ID.String(),
			RequestID:    c.GetHeader("X-Request-Id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			Metadata:     meta,
		})
	}
	c.JSON(http.StatusCreated, created)
}

func (h *providerHandler) adminUpdateProvider(c *gin.Context) {
	claims := mustClaims(c)
	pid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req provider.UpdateProviderInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	updated, err := h.svc.UpdateProvider(c.Request.Context(), pid, req)
	if err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		meta, _ := json.Marshal(map[string]any{
			"name":        updated.Name,
			"category":    updated.Category,
			"base_url":    updated.BaseURL,
			"key_updated": req.ClearAPIKey || (req.APIKey != nil && strings.TrimSpace(*req.APIKey) != ""),
			"is_default":  updated.IsDefault,
			"enabled":     updated.Enabled,
		})
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.provider.updated",
			Severity:     audit.SeverityHigh,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			ResourceType: "provider",
			ResourceID:   updated.ID.String(),
			RequestID:    c.GetHeader("X-Request-Id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			Metadata:     meta,
		})
	}
	c.JSON(http.StatusOK, updated)
}

func (h *providerHandler) adminDeleteProvider(c *gin.Context) {
	claims := mustClaims(c)
	pid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.svc.DeleteProvider(c.Request.Context(), pid); err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.provider.deleted",
			Severity:     audit.SeverityHigh,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			ResourceType: "provider",
			ResourceID:   pid.String(),
			RequestID:    c.GetHeader("X-Request-Id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
		})
	}
	c.Status(http.StatusNoContent)
}

func (h *providerHandler) adminTestProvider(c *gin.Context) {
	pid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	res, err := h.svc.TestProviderConnection(c.Request.Context(), pid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *providerHandler) adminListModels(c *gin.Context) {
	var providerID *uuid.UUID
	if rawPID := strings.TrimSpace(c.Query("provider_id")); rawPID != "" {
		parsed, err := uuid.Parse(rawPID)
		if err != nil {
			writeError(c, domain.ValidationError("invalid provider_id"))
			return
		}
		providerID = &parsed
	}
	items, err := h.svc.ListModels(c.Request.Context(), providerID, c.Query("model_type"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *providerHandler) adminCreateModel(c *gin.Context) {
	claims := mustClaims(c)
	var req provider.CreateModelInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	created, err := h.svc.CreateModel(c.Request.Context(), req)
	if err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		meta, _ := json.Marshal(map[string]any{
			"provider_id":  created.ProviderID.String(),
			"model_id":     created.ModelID,
			"display_name": created.DisplayName,
			"model_type":   created.ModelType,
			"is_default":   created.IsDefault,
			"enabled":      created.Enabled,
		})
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.model.created",
			Severity:     audit.SeverityInfo,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			ResourceType: "provider_model",
			ResourceID:   created.ID.String(),
			RequestID:    c.GetHeader("X-Request-Id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			Metadata:     meta,
		})
	}
	c.JSON(http.StatusCreated, created)
}

func (h *providerHandler) adminUpdateModel(c *gin.Context) {
	claims := mustClaims(c)
	mid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req provider.UpdateModelInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	updated, err := h.svc.UpdateModel(c.Request.Context(), mid, req)
	if err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		meta, _ := json.Marshal(map[string]any{
			"model_id":     updated.ModelID,
			"display_name": updated.DisplayName,
			"model_type":   updated.ModelType,
			"is_default":   updated.IsDefault,
			"enabled":      updated.Enabled,
		})
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.model.updated",
			Severity:     audit.SeverityInfo,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			ResourceType: "provider_model",
			ResourceID:   updated.ID.String(),
			RequestID:    c.GetHeader("X-Request-Id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			Metadata:     meta,
		})
	}
	c.JSON(http.StatusOK, updated)
}

func (h *providerHandler) adminDeleteModel(c *gin.Context) {
	claims := mustClaims(c)
	mid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.svc.DeleteModel(c.Request.Context(), mid); err != nil {
		writeError(c, err)
		return
	}
	if h.audit != nil {
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.model.deleted",
			Severity:     audit.SeverityHigh,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			ResourceType: "provider_model",
			ResourceID:   mid.String(),
			RequestID:    c.GetHeader("X-Request-Id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
		})
	}
	c.Status(http.StatusNoContent)
}
