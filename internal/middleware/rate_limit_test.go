package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

type counterHook struct {
	mu     sync.Mutex
	counts map[string]int64
}

func (h *counterHook) DialHook(next redis.DialHook) redis.DialHook          { return next }
func (h *counterHook) ProcessHook(next redis.ProcessHook) redis.ProcessHook { return next }
func (h *counterHook) ProcessPipelineHook(_ redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(_ context.Context, cmds []redis.Cmder) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, cmd := range cmds {
			if cmd.Name() == "incr" {
				key := cmd.Args()[1].(string)
				h.counts[key]++
				cmd.(*redis.IntCmd).SetVal(h.counts[key])
			}
		}
		return nil
	}
}
func TestRateLimitSeparatesVerifiedUsersSharingIP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rdb := redis.NewClient(&redis.Options{Addr: "unused"})
	defer rdb.Close()
	rdb.AddHook(&counterHook{counts: make(map[string]int64)})
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if c.GetHeader("X-Test-User") == "1" {
			c.Set(ctxUserID, uint(1))
			c.Set(ctxIsVerified, true)
		}
		if c.GetHeader("X-Test-User") == "2" {
			c.Set(ctxUserID, uint(2))
			c.Set(ctxIsVerified, true)
		}
		c.Next()
	})
	r.Use(RateLimit(rdb, "test", 2, time.Minute))
	r.GET("/", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	for _, tc := range []struct {
		user string
		want int
	}{{"1", 204}, {"1", 204}, {"2", 204}, {"2", 204}, {"1", 429}, {"2", 429}, {"", 204}, {"", 204}, {"", 429}} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "192.0.2.1:1234"
		req.Header.Set("X-Test-User", tc.user)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("user=%q got=%d want=%d", tc.user, w.Code, tc.want)
		}
	}
}
