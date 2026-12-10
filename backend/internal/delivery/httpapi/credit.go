package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/audit"
	"github.com/AspirinMX/yuki/internal/core/credit"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

type creditHandler struct {
	svc   *credit.Service
	audit *audit.Service
}

func parseJSONDecimalToMicros(raw json.RawMessage) (int64, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, domain.ValidationError("empty USD amount")
	}
	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			return 0, domain.ValidationError("invalid USD string: %v", err)
		}
		trimmed = s
	}
	return credit.ParseUSDToMicros(trimmed)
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

func (h *creditHandler) getSummary(c *gin.Context) {
	claims := mustClaims(c)
	summary, err := h.svc.MonthlySummary(
		c.Request.Context(),
		claims.UserID,
		strings.TrimSpace(c.Query("month")),
		queryInt(c, "tz_offset", 0),
	)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, summary)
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
	items, err := h.svc.ListLedgerFiltered(
		c.Request.Context(),
		claims.UserID,
		strings.TrimSpace(c.Query("month")),
		queryInt(c, "tz_offset", 0),
		strings.TrimSpace(c.Query("category")),
		queryInt(c, "limit", 50),
		queryInt(c, "offset", 0),
	)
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
	resp := gin.H{"items": books}
	if activeBook, activePrices, err := h.svc.ActivePriceBook(c.Request.Context()); err == nil {
		resp["active"] = activeBook
		resp["active_prices"] = activePrices
	}
	c.JSON(http.StatusOK, resp)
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
		DeltaUSDMicros  *int64          `json:"delta_usd_micros"`
		DeltaUSD        json.RawMessage `json:"delta_usd"`
		Kind            string          `json:"kind"`
		Reason          string          `json:"reason"`
		RequestID       string          `json:"request_id"`
		AllowNegative   bool            `json:"allow_negative"`
		ReversesEntryID *int64          `json:"reverses_entry_id"`
		Balance         *int64          `json:"balance"`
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

	var deltaMicros int64
	switch {
	case req.DeltaUSDMicros != nil:
		deltaMicros = *req.DeltaUSDMicros
	case len(req.DeltaUSD) > 0 && strings.TrimSpace(string(req.DeltaUSD)) != "null":
		parsed, err := parseJSONDecimalToMicros(req.DeltaUSD)
		if err != nil {
			writeError(c, err)
			return
		}
		deltaMicros = parsed
	default:
		writeError(c, domain.ValidationError("delta_usd_micros or delta_usd is required"))
		return
	}

	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		if deltaMicros > 0 {
			kind = credit.KindGrant
		} else {
			kind = credit.KindAdjustment
		}
	}
	actorID := claims.UserID
	entry, err := h.svc.AdminDelta(c.Request.Context(), credit.ApplyDeltaInput{
		UserID:          userID,
		DeltaUSDMicros:  deltaMicros,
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
	if h.audit != nil {
		meta, _ := json.Marshal(map[string]any{
			"delta_usd_micros":         entry.DeltaUSDMicros,
			"balance_after_usd_micros": entry.BalanceAfterUSDMicros,
			"kind":                     entry.Kind,
			"reason":                   entry.Reason,
		})
		_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
			Action:       "admin.credit.adjusted",
			Severity:     audit.SeverityInfo,
			Outcome:      audit.OutcomeSuccess,
			ActorType:    audit.ActorAdmin,
			ActorID:      claims.UserID.String(),
			TargetUserID: userID.String(),
			ResourceType: "credit_account",
			ResourceID:   userID.String(),
			RequestID:    c.GetString("request_id"),
			IP:           c.ClientIP(),
			UserAgent:    c.Request.UserAgent(),
			Metadata:     meta,
		})
	}
	c.JSON(http.StatusCreated, gin.H{"entry": entry, "account": acct})
}

func (h *creditHandler) adminCreatePriceBook(c *gin.Context) {
	claims := mustClaims(c)
	var req struct {
		Version       int        `json:"version"`
		EffectiveFrom *time.Time `json:"effective_from"`
		Publish       bool       `json:"publish"`
		Prices        []struct {
			ProductKey       string            `json:"product_key"`
			Meter            string            `json:"meter"`
			Dimensions       map[string]string `json:"dimensions,omitempty"`
			UnitSize         int64             `json:"unit_size"`
			USDMicrosPerUnit *int64            `json:"usd_micros_per_unit"`
			USDPerUnit       json.RawMessage   `json:"usd_per_unit"`
		} `json:"prices"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ValidationError("invalid json body: %v", err))
		return
	}
	if len(req.Prices) == 0 {
		writeError(c, domain.ValidationError("prices must contain at least one item"))
		return
	}

	prices := make([]credit.PriceInput, 0, len(req.Prices))
	for _, p := range req.Prices {
		var rateMicros int64
		switch {
		case p.USDMicrosPerUnit != nil:
			rateMicros = *p.USDMicrosPerUnit
		case len(p.USDPerUnit) > 0 && strings.TrimSpace(string(p.USDPerUnit)) != "null":
			parsed, err := parseJSONDecimalToMicros(p.USDPerUnit)
			if err != nil {
				writeError(c, domain.ValidationError("invalid usd_per_unit for %s/%s: %v", p.ProductKey, p.Meter, err))
				return
			}
			rateMicros = parsed
		default:
			writeError(c, domain.ValidationError("usd_micros_per_unit or usd_per_unit is required for %s/%s", p.ProductKey, p.Meter))
			return
		}
		prices = append(prices, credit.PriceInput{
			ProductKey:       strings.TrimSpace(p.ProductKey),
			Meter:            strings.TrimSpace(p.Meter),
			Dimensions:       p.Dimensions,
			UnitSize:         p.UnitSize,
			USDMicrosPerUnit: rateMicros,
		})
	}

	effective := time.Now().UTC()
	if req.EffectiveFrom != nil {
		effective = req.EffectiveFrom.UTC()
	}
	book, err := h.svc.CreatePriceBook(c.Request.Context(), credit.CreatePriceBookInput{
		Version:       req.Version,
		EffectiveFrom: effective,
		CreatedBy:     claims.UserID,
		Prices:        prices,
	})
	if err != nil {
		writeError(c, err)
		return
	}
	if req.Publish {
		book, err = h.svc.PublishPriceBook(c.Request.Context(), book.ID, claims.UserID)
		if err != nil {
			writeError(c, err)
			return
		}
		h.recordPriceBookPublished(c, claims.UserID, book, len(prices))
	}
	_, savedPrices, _ := h.svc.GetPriceBook(c.Request.Context(), book.ID)
	c.JSON(http.StatusCreated, gin.H{"book": book, "prices": savedPrices})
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
	_, savedPrices, _ := h.svc.GetPriceBook(c.Request.Context(), book.ID)
	h.recordPriceBookPublished(c, claims.UserID, book, len(savedPrices))
	c.JSON(http.StatusOK, gin.H{"book": book, "prices": savedPrices})
}

func (h *creditHandler) recordPriceBookPublished(c *gin.Context, actorID interface{ String() string }, book credit.PriceBook, priceCount int) {
	if h.audit == nil {
		return
	}
	meta, _ := json.Marshal(map[string]any{
		"version":     book.Version,
		"price_count": priceCount,
	})
	_, _ = h.audit.RecordControlPlane(c.Request.Context(), audit.Event{
		Action:       "admin.price_book.published",
		Severity:     audit.SeverityWarn,
		Outcome:      audit.OutcomeSuccess,
		ActorType:    audit.ActorAdmin,
		ActorID:      actorID.String(),
		ResourceType: "credit_price_book",
		ResourceID:   book.ID.String(),
		RequestID:    c.GetString("request_id"),
		IP:           c.ClientIP(),
		UserAgent:    c.Request.UserAgent(),
		Metadata:     meta,
	})
}
