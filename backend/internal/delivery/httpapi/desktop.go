package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/desktop"
)

type desktopHandler struct {
	svc *desktop.Service
}

func (h *desktopHandler) getStatus(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	inst, err := h.svc.GetStatus(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, inst)
}

func (h *desktopHandler) start(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	viewer, err := h.svc.Start(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	inst, err := h.svc.GetStatus(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"desktop": inst, "viewer": viewer})
}

func (h *desktopHandler) pause(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	inst, err := h.svc.Pause(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, inst)
}

func (h *desktopHandler) destroy(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.svc.Destroy(c.Request.Context(), claims.UserID, aid); err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "destroyed"})
}
