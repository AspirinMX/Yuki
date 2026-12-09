package httpapi

import (
	"errors"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/AspirinMX/yuki/internal/core/account"
	"github.com/AspirinMX/yuki/internal/core/domain"
)

const claimsContextKey = "auth_claims"

// RequireAuth validates an end-user Bearer JWT access token against `user_sessions JOIN users`.
// Administrator tokens are rejected.
func RequireAuth(accounts *account.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenStr, ok := extractBearerToken(c)
		if !ok {
			writeError(c, domain.ErrUnauthorized)
			return
		}
		claims, err := accounts.ParseAccessToken(c.Request.Context(), tokenStr)
		if err != nil {
			if !errors.Is(err, domain.ErrUnauthorized) && !errors.Is(err, domain.ErrUserSuspended) {
				err = errors.New("unable to verify session")
			}
			writeError(c, err)
			return
		}
		c.Set(claimsContextKey, claims)
		c.Next()
	}
}

// RequireAdmin validates an administrator Bearer JWT access token against `admin_sessions JOIN admins`.
// End-user tokens are rejected.
func RequireAdmin(accounts *account.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenStr, ok := extractBearerToken(c)
		if !ok {
			writeError(c, domain.ErrUnauthorized)
			return
		}
		claims, err := accounts.ParseAdminAccessToken(c.Request.Context(), tokenStr)
		if err != nil {
			if !errors.Is(err, domain.ErrUnauthorized) && !errors.Is(err, domain.ErrUserSuspended) {
				err = errors.New("unable to verify admin session")
			}
			writeError(c, err)
			return
		}
		c.Set(claimsContextKey, claims)
		c.Next()
	}
}

// RequireSuperAdmin restricts an already RequireAdmin-protected route to super_admin accounts.
func RequireSuperAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		claims := mustClaims(c)
		if claims.Principal != account.PrincipalAdmin || claims.Role != account.RoleSuperAdmin {
			writeError(c, domain.ErrForbidden)
			return
		}
		c.Next()
	}
}

func extractBearerToken(c *gin.Context) (string, bool) {
	authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
	if !strings.HasPrefix(authHeader, "Bearer ") {
		return "", false
	}
	tok := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
	return tok, tok != ""
}

func mustClaims(c *gin.Context) account.AuthClaims {
	v, _ := c.Get(claimsContextKey)
	claims, _ := v.(account.AuthClaims)
	return claims
}
