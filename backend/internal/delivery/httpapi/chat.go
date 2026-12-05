package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

type chatHandler struct {
	svc *chat.Service
}

func (h *chatHandler) syncBootstrap(c *gin.Context) {
	claims := mustClaims(c)
	payload, err := h.svc.SyncBootstrap(c.Request.Context(), claims.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, payload)
}

func (h *chatHandler) syncDelta(c *gin.Context) {
	claims := mustClaims(c)
	// Query format: ?cursors=<asstUUID>:<seq>,<asstUUID2>:<seq>
	cursors := make(map[uuid.UUID]int64)
	if raw := strings.TrimSpace(c.Query("cursors")); raw != "" {
		for _, pair := range strings.Split(raw, ",") {
			parts := strings.SplitN(strings.TrimSpace(pair), ":", 2)
			if len(parts) != 2 {
				continue
			}
			aid, err := id.Parse(parts[0])
			if err != nil {
				continue
			}
			seq, err := strconv.ParseInt(parts[1], 10, 64)
			if err != nil {
				continue
			}
			cursors[aid] = seq
		}
	}
	deltas, err := h.svc.SyncDelta(c.Request.Context(), claims.UserID, cursors, queryInt(c, "limit", 100))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deltas": deltas})
}

func (h *chatHandler) listTemplates(c *gin.Context) {
	tpls, err := h.svc.ListTemplates(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": tpls})
}

func (h *chatHandler) listAssistants(c *gin.Context) {
	claims := mustClaims(c)
	includeArchived := c.Query("include_archived") == "true"
	list, err := h.svc.ListAssistants(c.Request.Context(), claims.UserID, includeArchived)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
}

func (h *chatHandler) createAssistant(c *gin.Context) {
	claims := mustClaims(c)
	var req chat.CreateAssistantInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	asst, err := h.svc.CreateAssistant(c.Request.Context(), claims.UserID, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, asst)
}

func (h *chatHandler) getAssistant(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	asst, err := h.svc.GetAssistant(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, asst)
}

func (h *chatHandler) updateAssistant(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req chat.UpdateAssistantInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	asst, err := h.svc.UpdateAssistant(c.Request.Context(), claims.UserID, aid, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, asst)
}

func (h *chatHandler) requireActiveAssistant(c *gin.Context) {
	claims := mustClaims(c)
	assistantID, ok := parseUUIDParam(c, "id")
	if !ok {
		c.Abort()
		return
	}
	if _, err := h.svc.GetAssistant(c.Request.Context(), claims.UserID, assistantID); err != nil {
		writeError(c, err)
		c.Abort()
		return
	}
	c.Next()
}

func (h *chatHandler) deleteAssistant(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.svc.DeleteAssistant(c.Request.Context(), claims.UserID, aid); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *chatHandler) resetContext(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	epoch, msg, err := h.svc.ResetContext(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"current_epoch": epoch,
		"message":       msg,
	})
}

func (h *chatHandler) listMessages(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	beforeSeq, err := queryInt64Ptr(c, "before_seq")
	if err != nil {
		writeError(c, err)
		return
	}
	afterSeq, err := queryInt64Ptr(c, "after_seq")
	if err != nil {
		writeError(c, err)
		return
	}
	msgs, err := h.svc.ListMessages(c.Request.Context(), claims.UserID, aid, beforeSeq, afterSeq, queryInt(c, "limit", 50))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": msgs})
}

func (h *chatHandler) sendMessage(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req chat.SendUserMessageInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	msg, err := h.svc.SendUserMessage(c.Request.Context(), claims.UserID, aid, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, msg)
}

func (h *chatHandler) markRead(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		LastReadSeq int64 `json:"last_read_seq"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	newRead, unread, err := h.svc.MarkRead(c.Request.Context(), claims.UserID, aid, req.LastReadSeq)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"last_read_seq": newRead,
		"unread_count":  unread,
	})
}
