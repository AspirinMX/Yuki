package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/AspirinMX/yuki/internal/core/credit"
	"github.com/AspirinMX/yuki/internal/core/domain"
	"github.com/AspirinMX/yuki/pkg/id"
)

func writeError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	code := "internal_error"
	switch {
	case errors.Is(err, domain.ErrInvalidInput):
		status = http.StatusBadRequest
		code = "invalid_input"
	case errors.Is(err, credit.ErrInsufficient):
		status = http.StatusPaymentRequired
		code = "insufficient_credits"
	case errors.Is(err, credit.ErrFrozen):
		status = http.StatusForbidden
		code = "credit_account_frozen"
	case errors.Is(err, credit.ErrPriceMissing):
		status = http.StatusServiceUnavailable
		code = "credit_price_missing"
	case errors.Is(err, credit.ErrInvalidDelta):
		status = http.StatusBadRequest
		code = "invalid_credit_delta"
	case errors.Is(err, domain.ErrUnauthorized):
		status = http.StatusUnauthorized
		code = "unauthorized"
	case errors.Is(err, domain.ErrForbidden), errors.Is(err, domain.ErrUserSuspended):
		status = http.StatusForbidden
		code = "forbidden"
	case errors.Is(err, domain.ErrNotFound):
		status = http.StatusNotFound
		code = "not_found"
	case errors.Is(err, domain.ErrConflict):
		status = http.StatusConflict
		code = "conflict"
	}
	c.JSON(status, gin.H{
		"code":  code,
		"error": err.Error(),
	})
}

func parseUUIDParam(c *gin.Context, name string) (uuid.UUID, bool) {
	u, err := id.Parse(c.Param(name))
	if err != nil {
		writeError(c, domain.ValidationError("invalid %s: %v", name, err))
		return uuid.Nil, false
	}
	return u, true
}

func queryInt(c *gin.Context, key string, fallback int) int {
	raw := c.Query(key)
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}

func queryInt64Ptr(c *gin.Context, key string) (*int64, error) {
	raw := c.Query(key)
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, domain.ValidationError("invalid %s", key)
	}
	return &v, nil
}
