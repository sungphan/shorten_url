package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

const secret = "test-secret"

func token(t *testing.T, method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
	t.Helper()
	s, err := jwt.NewWithClaims(method, claims).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(AuthMiddleware(secret, func(context.Context, uint) (uint, error) { return 0, nil }))
	r.GET("/public", func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/auth", RequireAuth(false), func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/verified", RequireAuth(true), func(c *gin.Context) {
		id, _ := UserID(c)
		c.JSON(http.StatusOK, gin.H{"id": id})
	})
	return r
}

func do(r *gin.Engine, path, auth string) int {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

func TestAuth(t *testing.T) {
	r := newEngine()
	exp := time.Now().Add(time.Hour).Unix()
	verified := token(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"user_id": 7, "is_verified": true, "exp": exp})
	unverified := token(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"user_id": 7, "is_verified": false, "exp": exp})
	expired := token(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"user_id": 7, "exp": time.Now().Add(-time.Hour).Unix()})
	noExp := token(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"user_id": 7})
	wrongKey := token(t, jwt.SigningMethodHS256, []byte("other"), jwt.MapClaims{"user_id": 7, "exp": exp})
	hs512 := token(t, jwt.SigningMethodHS512, []byte(secret), jwt.MapClaims{"user_id": 7, "exp": exp})

	cases := []struct {
		path, auth string
		want       int
	}{
		{"/public", "", 200},
		{"/auth", "", 401},
		{"/verified", "", 401},
		{"/auth", "Bearer " + unverified, 200},
		{"/verified", "Bearer " + unverified, 403},
		{"/verified", "Bearer " + verified, 200},
		{"/public", "Bearer " + expired, 401},
		{"/public", "Bearer " + noExp, 401},
		{"/public", "Bearer " + wrongKey, 401},
		{"/public", "Bearer " + hs512, 401},
		{"/public", "Token abc", 401},
	}
	for _, c := range cases {
		if got := do(r, c.path, c.auth); got != c.want {
			t.Errorf("%s with %q: got %d, want %d", c.path, c.auth, got, c.want)
		}
	}
}

func TestPasswordResetRevokesOldToken(t *testing.T) {
	version := uint(0)
	r := gin.New()
	r.Use(AuthMiddleware(secret, func(context.Context, uint) (uint, error) { return version, nil }))
	r.GET("/links", RequireAuth(true), func(c *gin.Context) { c.Status(http.StatusOK) })
	makeToken := func(v int) string {
		return token(t, jwt.SigningMethodHS256, []byte(secret), jwt.MapClaims{"user_id": 7, "is_verified": true, "session_version": v, "exp": time.Now().Add(time.Hour).Unix()})
	}
	old := makeToken(0)
	if got := do(r, "/links", "Bearer "+old); got != 200 {
		t.Fatalf("before reset: %d", got)
	}
	version++
	if got := do(r, "/links", "Bearer "+old); got != 401 {
		t.Fatalf("old token after reset: %d", got)
	}
	if got := do(r, "/links", "Bearer "+makeToken(1)); got != 200 {
		t.Fatalf("new token after reset: %d", got)
	}
}

func TestFirebaseSessionRevocationAndOutage(t *testing.T) {
	var checkErr error
	r := gin.New()
	r.Use(AuthMiddleware(secret, func(context.Context, uint) (uint, error) { return 0, nil }, func(_ context.Context, got string) error {
		if got != "firebase-token" {
			t.Fatalf("got token %q", got)
		}
		return checkErr
	}))
	r.GET("/links", RequireAuth(true), func(c *gin.Context) { c.Status(http.StatusOK) })
	claims := jwt.MapClaims{"user_id": 7, "is_verified": true, "firebase_token": "firebase-token", "exp": time.Now().Add(time.Hour).Unix()}
	bearer := "Bearer " + token(t, jwt.SigningMethodHS256, []byte(secret), claims)
	if got := do(r, "/links", bearer); got != 200 {
		t.Fatalf("valid: %d", got)
	}
	checkErr = ErrInvalidSession
	if got := do(r, "/links", bearer); got != 401 {
		t.Fatalf("revoked: %d", got)
	}
	checkErr = errors.New("Firebase unavailable")
	if got := do(r, "/links", bearer); got != 503 {
		t.Fatalf("unavailable: %d", got)
	}
	delete(claims, "firebase_token")
	if got := do(r, "/links", "Bearer "+token(t, jwt.SigningMethodHS256, []byte(secret), claims)); got != 401 {
		t.Fatalf("legacy token: %d", got)
	}
}
