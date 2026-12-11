package handle

import (
	"github.com/gin-gonic/gin"
	"github.com/sung2708/shorten_url/internal/service"
	"net/http"
)

type UserHandler struct{ userService service.UserService }

func NewUserHandler(userService service.UserService) *UserHandler {
	return &UserHandler{userService: userService}
}

// OAuthLogin handles POST /api/v1/auth/oauth: exchanges a Firebase ID token
// (from "Sign in with Google") for this app's JWT.
func (h *UserHandler) OAuthLogin(ctx *gin.Context) {
	var input struct {
		AccessToken string `json:"access_token" binding:"required,max=8192"`
	}
	if err := ctx.ShouldBindJSON(&input); err != nil {
		respondBindError(ctx, err)
		return
	}
	token, user, err := h.userService.LoginWithOAuth(ctx.Request.Context(), input.AccessToken)
	if err != nil {
		respondError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"token": token, "user": user})
}
