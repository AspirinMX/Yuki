package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/sandbox"
)

type sandboxHandler struct {
	svc *sandbox.Service
}

func (h *sandboxHandler) getStatus(c *gin.Context) {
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

func (h *sandboxHandler) pause(c *gin.Context) {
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

func (h *sandboxHandler) reset(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	inst, err := h.svc.Reset(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, inst)
}
