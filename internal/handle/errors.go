package handle

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/sung2708/shorten_url/internal/service"
)

var errorStatus = []struct {
	err    error
	status int
}{
	{service.ErrNotFound, http.StatusNotFound},
	{service.ErrForbidden, http.StatusForbidden},
	{service.ErrInvalidURL, http.StatusBadRequest},
	{service.ErrBlockedURL, http.StatusBadRequest},
	{service.ErrInvalidAlias, http.StatusBadRequest},
	{service.ErrReservedAlias, http.StatusBadRequest},
	{service.ErrAliasTaken, http.StatusConflict},
	{service.ErrAliasNeedsLogin, http.StatusForbidden},
	{service.ErrInvalidExpiry, http.StatusBadRequest},
	{service.ErrInvalidPage, http.StatusBadRequest},
	{service.ErrLinkExpired, http.StatusGone},
	{service.ErrOAuthDisabled, http.StatusServiceUnavailable},
	{service.ErrInvalidOAuthToken, http.StatusUnauthorized},
	{service.ErrOAuthNoEmail, http.StatusBadRequest},
	{service.ErrOAuthEmailNeedsVerification, http.StatusForbidden},
}

// respondError maps known service errors to a status and message. Unknown errors
// are logged and reported as a generic 500, so internals never reach the client.
func respondError(c *gin.Context, err error) {
	for _, e := range errorStatus {
		if errors.Is(err, e.err) {
			c.AbortWithStatusJSON(e.status, gin.H{"error": e.err.Error()})
			return
		}
	}
	log.Printf("%s %s: %v", c.Request.Method, c.FullPath(), err)
	c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
}

// respondBindError turns request-binding failures into a short, readable 400
// instead of the validator's raw "Key: 'X' Error:Field validation ..." text.
func respondBindError(c *gin.Context, err error) {
	var verrs validator.ValidationErrors
	if !errors.As(err, &verrs) || len(verrs) == 0 {
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": describeFieldError(verrs[0])})
}

func describeFieldError(fe validator.FieldError) string {
	field := strings.ToLower(fe.Field())
	switch fe.Tag() {
	case "required":
		return field + " is required"
	case "email":
		return "email is not a valid email address"
	case "min":
		return fmt.Sprintf("%s must be at least %s characters", field, fe.Param())
	case "max":
		return fmt.Sprintf("%s must be at most %s characters", field, fe.Param())
	case "len":
		return fmt.Sprintf("%s must be exactly %s characters", field, fe.Param())
	case "numeric":
		return field + " must contain only digits"
	default:
		return field + " is invalid"
	}
}
