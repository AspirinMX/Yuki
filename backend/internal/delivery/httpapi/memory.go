package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/internal/core/memory/archive"
	"github.com/AspirinMX/yuki/internal/core/memory/episodic"
	"github.com/AspirinMX/yuki/pkg/id"
)

type memoryHandler struct {
	episodic *episodic.Service
	archive  *archive.Service
}

// ===== L2 Episodic Memory Endpoints =====

func (h *memoryHandler) listEpisodic(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	items, err := h.episodic.List(c.Request.Context(), episodic.ListFilter{
		UserID:            claims.UserID,
		AssistantID:       aid,
		Scope:             strings.TrimSpace(c.Query("scope")),
		Tag:               strings.TrimSpace(c.Query("tag")),
		IncludeHistorical: c.Query("include_historical") == "true",
		Limit:             queryInt(c, "limit", 50),
		Offset:            queryInt(c, "offset", 0),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *memoryHandler) listEpisodicTags(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	tags, err := h.episodic.ListTopTags(c.Request.Context(), claims.UserID, aid, queryInt(c, "limit", 30))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"tags": tags})
}

func (h *memoryHandler) createEpisodic(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		Scope        string   `json:"scope"`
		Content      string   `json:"content"`
		Tags         []string `json:"tags"`
		EventAt      string   `json:"event_at"`
		SupersedesID string   `json:"supersedes_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	in := episodic.RecordInput{
		UserID:      claims.UserID,
		AssistantID: aid,
		Scope:       req.Scope,
		Content:     req.Content,
		Tags:        req.Tags,
	}
	if strings.TrimSpace(req.EventAt) != "" {
		ts, err := time.Parse(time.RFC3339, strings.TrimSpace(req.EventAt))
		if err != nil {
			writeError(c, domain.ValidationError("invalid event_at RFC3339 timestamp"))
			return
		}
		in.EventAt = &ts
	}
	if strings.TrimSpace(req.SupersedesID) != "" {
		sid, err := id.Parse(req.SupersedesID)
		if err != nil {
			writeError(c, err)
			return
		}
		in.SupersedesID = &sid
	}
	mem, err := h.episodic.Record(c.Request.Context(), in)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, mem)
}

func (h *memoryHandler) updateEpisodic(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	mid, ok := parseUUIDParam(c, "memory_id")
	if !ok {
		return
	}
	var req struct {
		Content    *string   `json:"content"`
		Tags       *[]string `json:"tags"`
		Invalidate bool      `json:"invalidate"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	in := episodic.UpdateInput{
		UserID:      claims.UserID,
		AssistantID: aid,
		MemoryID:    mid,
		Content:     req.Content,
		Invalidate:  req.Invalidate,
	}
	if req.Tags != nil {
		in.Tags = *req.Tags
		in.HasTags = true
	}
	mem, err := h.episodic.Update(c.Request.Context(), in)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, mem)
}

func (h *memoryHandler) deleteEpisodic(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	mid, ok := parseUUIDParam(c, "memory_id")
	if !ok {
		return
	}
	if err := h.episodic.Delete(c.Request.Context(), claims.UserID, aid, mid); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *memoryHandler) searchEpisodic(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		Query             string `json:"query"`
		Scope             string `json:"scope"`
		IncludeHistorical bool   `json:"include_historical"`
		TimeFrom          string `json:"time_from"`
		TimeTo            string `json:"time_to"`
		TopK              int    `json:"top_k"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	in := episodic.SearchInput{
		UserID:            claims.UserID,
		AssistantID:       aid,
		Query:             req.Query,
		Scope:             req.Scope,
		IncludeHistorical: req.IncludeHistorical,
		TopK:              req.TopK,
	}
	if strings.TrimSpace(req.TimeFrom) != "" {
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(req.TimeFrom)); err == nil {
			in.TimeFrom = &ts
		}
	}
	if strings.TrimSpace(req.TimeTo) != "" {
		if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(req.TimeTo)); err == nil {
			in.TimeTo = &ts
		}
	}
	hits, err := h.episodic.Search(c.Request.Context(), in)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"hits": hits})
}

// ===== L3 Archive Knowledge Base Endpoints =====

func (h *memoryHandler) listArchiveDocs(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	docs, err := h.archive.ListDocuments(c.Request.Context(), archive.ListDocumentsFilter{
		UserID:      claims.UserID,
		AssistantID: aid,
		SourceType:  strings.TrimSpace(c.Query("source_type")),
		Limit:       queryInt(c, "limit", 50),
		Offset:      queryInt(c, "offset", 0),
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": docs})
}

func (h *memoryHandler) ingestArchiveDoc(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		Scope      string `json:"scope"`
		SourceType string `json:"source_type"`
		AssetID    string `json:"asset_id"`
		Title      string `json:"title"`
		SourceURL  string `json:"source_url"`
		Content    string `json:"content"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}

	// If asset_id is supplied without raw text content, run unified Image + PDF Responses extraction.
	if strings.TrimSpace(req.AssetID) != "" && strings.TrimSpace(req.Content) == "" {
		assetID, err := id.Parse(req.AssetID)
		if err != nil {
			writeError(c, err)
			return
		}
		doc, err := h.archive.IngestVisualAsset(c.Request.Context(), archive.IngestVisualInput{
			UserID:      claims.UserID,
			AssistantID: aid,
			Scope:       req.Scope,
			AssetID:     assetID,
			Title:       req.Title,
		})
		if err != nil {
			writeError(c, err)
			return
		}
		c.JSON(http.StatusCreated, doc)
		return
	}

	var assetPtr *uuid.UUID
	if strings.TrimSpace(req.AssetID) != "" {
		parsed, err := id.Parse(req.AssetID)
		if err != nil {
			writeError(c, err)
			return
		}
		assetPtr = &parsed
	}
	doc, err := h.archive.IngestTextDocument(c.Request.Context(), archive.IngestTextInput{
		UserID:      claims.UserID,
		AssistantID: aid,
		Scope:       req.Scope,
		SourceType:  req.SourceType,
		AssetID:     assetPtr,
		Title:       req.Title,
		SourceURL:   req.SourceURL,
		Content:     req.Content,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, doc)
}

func (h *memoryHandler) deleteArchiveDoc(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	docID, ok := parseUUIDParam(c, "doc_id")
	if !ok {
		return
	}
	if err := h.archive.DeleteDocument(c.Request.Context(), claims.UserID, aid, docID); err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *memoryHandler) searchArchive(c *gin.Context) {
	claims := mustClaims(c)
	aid, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	var req struct {
		Query           string `json:"query"`
		SourceType      string `json:"source_type"`
		DocID           string `json:"doc_id"`
		Scope           string `json:"scope"`
		ExpandNeighbors bool   `json:"expand_neighbors"`
		TopK            int    `json:"top_k"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	var docPtr *uuid.UUID
	if strings.TrimSpace(req.DocID) != "" {
		parsed, err := id.Parse(req.DocID)
		if err != nil {
			writeError(c, err)
			return
		}
		docPtr = &parsed
	}
	hits, err := h.archive.Search(c.Request.Context(), archive.SearchInput{
		UserID:          claims.UserID,
		AssistantID:     aid,
		Query:           req.Query,
		SourceType:      req.SourceType,
		DocID:           docPtr,
		Scope:           req.Scope,
		ExpandNeighbors: req.ExpandNeighbors,
		TopK:            req.TopK,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"hits": hits})
}
