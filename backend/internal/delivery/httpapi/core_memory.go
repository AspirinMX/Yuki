package httpapi

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/core"
)

type coreMemoryHandler struct {
	svc *core.Service
}

func (h *coreMemoryHandler) getTree(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	tree, err := h.svc.GetTree(c.Request.Context(), claims.UserID, aid)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, tree)
}

func (h *coreMemoryHandler) createSection(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		Slug        string `json:"slug"`
		Title       string `json:"title"`
		Description string `json:"description"`
		SortOrder   int    `json:"sort_order"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	sec, err := h.svc.CreateSection(c.Request.Context(), core.CreateSectionInput{
		UserID:      claims.UserID,
		AssistantID: aid,
		Slug:        req.Slug,
		Title:       req.Title,
		Description: req.Description,
		SortOrder:   req.SortOrder,
		UpdatedBy:   core.UpdatedByUser,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, sec)
}

func (h *coreMemoryHandler) updateSection(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	sid, ok := parseUUIDParam(c, "section_id")
	if !ok {
		return
	}
	var req struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
		SortOrder   *int    `json:"sort_order"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	sec, err := h.svc.UpdateSection(c.Request.Context(), claims.UserID, aid, sid, req.Title, req.Description, req.SortOrder, core.UpdatedByUser)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, sec)
}

func (h *coreMemoryHandler) deleteSection(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	sid, ok := parseUUIDParam(c, "section_id")
	if !ok {
		return
	}
	if err := h.svc.DeleteSection(c.Request.Context(), claims.UserID, aid, sid, core.UpdatedByUser); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *coreMemoryHandler) addEntry(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		SectionSlug string `json:"section_slug"`
		EntryKey    string `json:"entry_key"`
		Content     string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	entry, err := h.svc.AddEntry(c.Request.Context(), core.AddEntryInput{
		UserID:      claims.UserID,
		AssistantID: aid,
		SectionSlug: req.SectionSlug,
		EntryKey:    req.EntryKey,
		Content:     req.Content,
		UpdatedBy:   core.UpdatedByUser,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, entry)
}

func (h *coreMemoryHandler) updateEntry(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	eid, ok := parseUUIDParam(c, "entry_id")
	if !ok {
		return
	}
	var req struct {
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	entry, err := h.svc.UpdateEntry(c.Request.Context(), core.UpdateEntryInput{
		UserID:      claims.UserID,
		AssistantID: aid,
		EntryID:     eid,
		Content:     req.Content,
		UpdatedBy:   core.UpdatedByUser,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, entry)
}

func (h *coreMemoryHandler) deleteEntry(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	eid, ok := parseUUIDParam(c, "entry_id")
	if !ok {
		return
	}
	if err := h.svc.DeleteEntry(c.Request.Context(), core.DeleteEntryInput{
		UserID:      claims.UserID,
		AssistantID: aid,
		EntryID:     eid,
		UpdatedBy:   core.UpdatedByUser,
	}); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *coreMemoryHandler) listChangelog(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	afterRev, err := queryInt64Ptr(c, "after_rev")
	if err != nil {
		writeError(c, err)
		return
	}
	var after int64
	if afterRev != nil {
		after = *afterRev
	}
	entries, latestRev, err := h.svc.ListChangelog(c.Request.Context(), claims.UserID, aid, after, queryInt(c, "limit", 50))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"latest_rev": latestRev,
		"items":      entries,
	})
}
