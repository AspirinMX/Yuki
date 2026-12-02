package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/agent"
	"github.com/AspirinMX/yuki/internal/core/chat"
)

type agentHandler struct {
	engine     *agent.Engine
	dispatcher chat.LoopDispatcher
}

func (h *agentHandler) getContextStatus(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	status, err := h.engine.GetContextStatus(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, status)
}

func (h *agentHandler) compactContext(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	cp, err := h.engine.CompactNow(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, cp)
}

func (h *agentHandler) listRuns(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	runs, err := h.engine.ListRuns(c.Request.Context(), claims.UserID, aid, queryInt(c, "limit", 30), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": runs})
}

func (h *agentHandler) getRun(c *gin.Context) {
	claims := mustClaims(c)
	runID, ok := parseUUIDParam(c, "run_id")
	if !ok {
		return
	}
	run, err := h.engine.GetRun(c.Request.Context(), claims.UserID, runID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, run)
}

func (h *agentHandler) getRunTrace(c *gin.Context) {
	claims := mustClaims(c)
	runID, ok := parseUUIDParam(c, "run_id")
	if !ok {
		return
	}
	trace, err := h.engine.GetRunTrace(c.Request.Context(), claims.UserID, runID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, trace)
}

func (h *agentHandler) cancelRun(c *gin.Context) {
	claims := mustClaims(c)
	runID, ok := parseUUIDParam(c, "run_id")
	if !ok {
		return
	}
	run, err := h.engine.GetRun(c.Request.Context(), claims.UserID, runID)
	if err != nil {
		writeError(c, err)
		return
	}
	if h.dispatcher != nil {
		rID := run.ID
		if err := h.dispatcher.SignalCancel(c.Request.Context(), claims.UserID, run.AssistantID, &rID); err != nil {
			writeError(c, err)
			return
		}
	}
	c.JSON(http.StatusAccepted, gin.H{"status": "cancel_requested", "run_id": run.ID})
}
