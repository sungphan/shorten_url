package middleware

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

var ErrInvalidSession = errors.New("invalid session")

const (
	ctxUserID         = "user_id"
	ctxIsVerified     = "is_verified"
	ctxSessionVersion = "session_version"
)

// AuthMiddleware parses an optional Bearer token. Requests without one continue
// anonymously; requests with an invalid one are rejected.
func AuthMiddleware(jwtSecret string, sessionVersion func(context.Context, uint) (uint, error), firebaseCheck ...func(context.Context, string) error) gin.HandlerFunc {
	secret := []byte(jwtSecret)
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.Next()
			return
		}
		tokenString, found := strings.CutPrefix(authHeader, "Bearer ")
		if !found || tokenString == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "bearer token not found"})
			return
		}

		claims := jwt.MapClaims{}
		token, err := jwt.ParseWithClaims(tokenString, claims,
			func(*jwt.Token) (interface{}, error) { return secret, nil },
			jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
			jwt.WithExpirationRequired(),
		)
		if err != nil || !token.Valid {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}

		if len(firebaseCheck) > 0 {
			firebaseToken, _ := claims["firebase_token"].(string)
			if firebaseToken == "" {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
				return
			}
			if err := firebaseCheck[0](c.Request.Context(), firebaseToken); err != nil {
				if errors.Is(err, ErrInvalidSession) {
					c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
				} else {
					c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "session validation unavailable"})
				}
				return
			}
		}
		userIDFloat, ok := claims["user_id"].(float64)
		if !ok || userIDFloat <= 0 || userIDFloat != math.Trunc(userIDFloat) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}
		version := float64(0)
		if v, present := claims["session_version"]; present {
			var valid bool
			version, valid = v.(float64)
			if !valid || version < 0 || version != math.Trunc(version) {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
				return
			}
		}
		current, err := sessionVersion(c.Request.Context(), uint(userIDFloat))
		if err != nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "session validation unavailable"})
			return
		}
		if float64(current) != version {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}
		verified, _ := claims["is_verified"].(bool)

		c.Set(ctxUserID, uint(userIDFloat))
		c.Set(ctxIsVerified, verified)
		c.Set(ctxSessionVersion, uint(version))
		c.Next()
	}
}

// UserID returns the authenticated user's id, if any.
func UserID(c *gin.Context) (uint, bool) {
	v, ok := c.Get(ctxUserID)
	if !ok {
		return 0, false
	}
	id, ok := v.(uint)
	return id, ok
}

// RequireAuth rejects anonymous requests. With verified set, it also rejects
// accounts that have not confirmed their email.
func RequireAuth(verified bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, ok := UserID(c); !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "login required"})
			return
		}
		if verified && !c.GetBool(ctxIsVerified) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "account is not verified"})
			return
		}
		c.Next()
	}
}

// Verified reports whether the bearer token represents a verified account.
func Verified(c *gin.Context) bool { return c.GetBool(ctxIsVerified) }

func SessionVersion(c *gin.Context) uint {
	v, _ := c.Get(ctxSessionVersion)
	version, _ := v.(uint)
	return version
}
