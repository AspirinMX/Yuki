package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/credit"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

type creditHandler struct {
	svc *credit.Service
}

func (h *creditHandler) getAccount(c *gin.Context) {
	claims := mustClaims(c)
	acct, err := h.svc.Account(c.Request.Context(), claims.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, acct)
}

func (h *creditHandler) listUsage(c *gin.Context) {
	claims := mustClaims(c)
	items, err := h.svc.ListUsage(c.Request.Context(), claims.UserID, queryInt(c, "limit", 50), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *creditHandler) listLedger(c *gin.Context) {
	claims := mustClaims(c)
	items, err := h.svc.ListLedger(c.Request.Context(), claims.UserID, queryInt(c, "limit", 50), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *creditHandler) listPriceBooks(c *gin.Context) {
	books, err := h.svc.ListPriceBooks(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": books})
}

func (h *creditHandler) listProducts(c *gin.Context) {
	products, err := h.svc.ListProducts(c.Request.Context())
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": products})
}

// Admin handlers.

func (h *creditHandler) adminListAccounts(c *gin.Context) {
	items, total, err := h.svc.ListAccounts(c.Request.Context(), strings.TrimSpace(c.Query("q")), queryInt(c, "limit", 50), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

func (h *creditHandler) adminGetAccount(c *gin.Context) {
	userID, ok := parseUUIDParam(c, "user_id")
	if !ok {
		return
	}
	acct, err := h.svc.Account(c.Request.Context(), userID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, acct)
}

func (h *creditHandler) adminListLedger(c *gin.Context) {
	userID, ok := parseUUIDParam(c, "user_id")
	if !ok {
		return
	}
	items, err := h.svc.ListLedger(c.Request.Context(), userID, queryInt(c, "limit", 50), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *creditHandler) adminListUsage(c *gin.Context) {
	userID, ok := parseUUIDParam(c, "user_id")
	if !ok {
		return
	}
	items, err := h.svc.ListUsage(c.Request.Context(), userID, queryInt(c, "limit", 50), queryInt(c, "offset", 0))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *creditHandler) adminAdjust(c *gin.Context) {
	claims := mustClaims(c)
	userID, ok := parseUUIDParam(c, "user_id")
	if !ok {
		return
	}
	var req struct {
		Delta           int64  `json:"delta"`
		Kind            string `json:"kind"`
		Reason          string `json:"reason"`
		RequestID       string `json:"request_id"`
		AllowNegative   bool   `json:"allow_negative"`
		ReversesEntryID *int64 `json:"reverses_entry_id"`
		Balance         *int64 `json:"balance"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if req.Balance != nil {
		writeError(c, domain.ValidationError("balance cannot be set directly; submit a signed delta"))
		return
	}
	if strings.TrimSpace(req.RequestID) == "" {
		writeError(c, domain.ValidationError("request_id is required"))
		return
	}
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		if req.Delta > 0 {
			kind = credit.KindGrant
		} else {
			kind = credit.KindAdjustment
		}
	}
	actorID := claims.UserID
	entry, err := h.svc.AdminDelta(c.Request.Context(), credit.ApplyDeltaInput{
		UserID:          userID,
		Delta:           req.Delta,
		Kind:            kind,
		Reason:          req.Reason,
		ActorID:         &actorID,
		ReferenceType:   "admin",
		ReferenceID:     req.RequestID,
		ReversesEntryID: req.ReversesEntryID,
		AllowNegative:   req.AllowNegative,
		IdempotencyKey:  "admin:" + claims.UserID.String() + ":" + req.RequestID,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	acct, err := h.svc.Account(c.Request.Context(), userID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"entry": entry, "account": acct})
}

func (h *creditHandler) adminCreatePriceBook(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		Version       int                 `json:"version"`
		EffectiveFrom *time.Time          `json:"effective_from"`
		Prices        []credit.PriceInput `json:"prices"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	effective := time.Now().UTC()
	if req.EffectiveFrom != nil {
		effective = req.EffectiveFrom.UTC()
	}
	book, err := h.svc.CreatePriceBook(c.Request.Context(), credit.CreatePriceBookInput{
		Version:       req.Version,
		EffectiveFrom: effective,
		CreatedBy:     claims.UserID,
		Prices:        req.Prices,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, book)
}

func (h *creditHandler) adminGetPriceBook(c *gin.Context) {
	bookID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	book, prices, err := h.svc.GetPriceBook(c.Request.Context(), bookID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"book": book, "prices": prices})
}

func (h *creditHandler) adminPublishPriceBook(c *gin.Context) {
	claims := mustClaims(c)
	bookID, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	book, err := h.svc.PublishPriceBook(c.Request.Context(), bookID, claims.UserID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, book)
}
