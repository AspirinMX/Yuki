package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/chat"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

func (h *chatHandler) listUserSchedules(c *gin.Context) {
	claims := mustClaims(c)
	list, err := h.svc.ListUserSchedules(c.Request.Context(), claims.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	if list == nil {
		list = []chat.AssistantSchedule{}
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
}

func (h *chatHandler) listSchedules(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	list, err := h.svc.ListSchedules(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
}

func (h *chatHandler) createSchedule(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req chat.CreateScheduleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	sched, err := h.svc.CreateSchedule(c.Request.Context(), claims.UserID, aid, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, sched)
}

func (h *chatHandler) updateSchedule(c *gin.Context) {
	claims := mustClaims(c)
	sid, ok := parseUUIDParam(c, "schedule_id")
	if !ok {
		return
	}
	var req chat.UpdateScheduleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	sched, err := h.svc.UpdateSchedule(c.Request.Context(), claims.UserID, sid, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, sched)
}

func (h *chatHandler) deleteSchedule(c *gin.Context) {
	claims := mustClaims(c)
	sid, ok := parseUUIDParam(c, "schedule_id")
	if !ok {
		return
	}
	if err := h.svc.DeleteSchedule(c.Request.Context(), claims.UserID, sid); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
