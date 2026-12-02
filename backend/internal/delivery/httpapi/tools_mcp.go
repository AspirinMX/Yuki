package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

type toolsMCPHandler struct {
	engine *agent.Engine
	mcp    *agent.MCPService
}

func (h *toolsMCPHandler) listTools(c *gin.Context) {
	claims := mustClaims(c)
	specs := h.engine.ListAvailableTools(c.Request.Context(), claims.UserID)
	c.JSON(http.StatusOK, gin.H{"items": specs})
}

func (h *toolsMCPHandler) listMCPServers(c *gin.Context) {
	claims := mustClaims(c)
	list, err := h.mcp.ListServers(c.Request.Context(), claims.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": list})
}

func (h *toolsMCPHandler) createMCPServer(c *gin.Context) {
	claims := mustClaims(c)
	var req agent.CreateMCPServerInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	srv, err := h.mcp.CreateServer(c.Request.Context(), claims.UserID, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, srv)
}

func (h *toolsMCPHandler) updateMCPServer(c *gin.Context) {
	claims := mustClaims(c)
	sid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req agent.UpdateMCPServerInput
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	srv, err := h.mcp.UpdateServer(c.Request.Context(), claims.UserID, sid, req)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, srv)
}

func (h *toolsMCPHandler) deleteMCPServer(c *gin.Context) {
	claims := mustClaims(c)
	sid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.mcp.DeleteServer(c.Request.Context(), claims.UserID, sid); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
