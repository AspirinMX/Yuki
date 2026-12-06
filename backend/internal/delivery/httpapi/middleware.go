package httpapi

import (
	"errors"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

const claimsContextKey = "auth_claims"

// RequireAuth validates the Bearer JWT access token and injects account.AuthClaims into Gin context.
func RequireAuth(accounts *account.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		if !strings.HasPrefix(authHeader, "Bearer ") {
			writeError(c, domain.ErrUnauthorized)
			c.Abort()
			return
		}
		tokenStr := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		claims, err := accounts.ParseAccessToken(c.Request.Context(), tokenStr)
		if err != nil {
			if !errors.Is(err, domain.ErrUnauthorized) && !errors.Is(err, domain.ErrUserSuspended) {
				err = errors.New("unable to verify session")
			}
			writeError(c, err)
			c.Abort()
			return
		}
		c.Set(claimsContextKey, claims)
		c.Next()
	}
}

// RequireAdmin enforces RBAC role == "admin". Must be mounted after RequireAuth.
func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		claims := mustClaims(c)
		if claims.Role != account.RoleAdmin {
			writeError(c, domain.ErrForbidden)
			c.Abort()
			return
		}
		c.Next()
	}
}

func mustClaims(c *gin.Context) account.AuthClaims {
	v, _ := c.Get(claimsContextKey)
	claims, _ := v.(account.AuthClaims)
	return claims
}
