package middleware

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// RateLimit uses the verified user after authentication and the client IP before it.
func RateLimit(rdb *redis.Client, name string, limit int64, window time.Duration, failClosed ...bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		bucket := time.Now().Unix() / int64(window.Seconds())
		principal := "ip:" + c.ClientIP()
		if userID, ok := UserID(c); ok && Verified(c) {
			principal = "user:" + strconv.FormatUint(uint64(userID), 10)
		}
		key := fmt.Sprintf("rl:%s:%s:%d", name, principal, bucket)

		pipe := rdb.TxPipeline()
		incr := pipe.Incr(ctx, key)
		pipe.Expire(ctx, key, window)
		if _, err := pipe.Exec(ctx); err != nil {
			if len(failClosed) > 0 && failClosed[0] {
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "rate limit unavailable"})
				return
			}
			log.Printf("rate limit %s: redis error, allowing request: %v", name, err)
			c.Next()
			return
		}

		if incr.Val() > limit {
			c.Header("Retry-After", strconv.Itoa(int(window.Seconds())))
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "too many requests, try again later"})
			return
		}
		c.Next()
	}
}
