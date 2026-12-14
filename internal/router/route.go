package router

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/sung2708/shorten_url/internal/config"
	"github.com/sung2708/shorten_url/internal/handle"
	"github.com/sung2708/shorten_url/internal/middleware"
	"github.com/sung2708/shorten_url/internal/repository"
	"github.com/sung2708/shorten_url/internal/service"
	"github.com/sung2708/shorten_url/internal/web"
	"gorm.io/gorm"
)

type Services struct {
	URL  service.UrlService
	User service.UserService
}

func NewServices(cfg *config.Config, db *gorm.DB, rdb *redis.Client) *Services {
	userRepo := repository.NewUserRepository(db)
	urlRepo := repository.NewURLRepository(db)

	return &Services{
		URL:  service.NewUrlService(urlRepo, cfg.BlockedHosts),
		User: userService(cfg, userRepo),
	}
}

func userService(cfg *config.Config, repo repository.UserRepository) *service.UserServiceImpl {
	svc := service.NewUserService(repo, cfg.JWTSecret)
	if cfg.FirebaseProjectID != "" && cfg.FirebaseAPIKey != "" && cfg.FirebaseAuthDomain != "" {
		svc.WithOAuth(service.NewFirebaseVerifier(cfg.FirebaseProjectID, cfg.FirebaseCredentials))
	} else {
		log.Println("Firebase web configuration not set: Google sign-in is disabled")
	}
	return svc
}

func Setup(cfg *config.Config, svc *Services, rdb *redis.Client) *gin.Engine {
	r := gin.Default()
	if config.GetConfigOptional("SEO_NOINDEX", "false") == "true" {
		r.Use(func(c *gin.Context) { c.Header("X-Robots-Tag", "noindex, nofollow"); c.Next() })
	}

	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		log.Fatalf("invalid TRUSTED_PROXIES: %v", err)
	}
	// On platforms whose edge sets a single client-IP header that callers
	// cannot forge (Render: CF-Connecting-IP), read the IP from it.
	if cfg.ClientIPHeader != "" {
		r.TrustedPlatform = cfg.ClientIPHeader
	}

	// CORS must run before auth: otherwise a 401 goes out without CORS headers
	// and the browser reports a CORS error instead of the real one.
	if len(cfg.AllowedOrigins) > 0 {
		r.Use(cors.New(cors.Config{
			AllowOrigins:     cfg.AllowedOrigins,
			AllowMethods:     []string{"POST", "GET", "PUT", "PATCH", "DELETE", "OPTIONS"},
			AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
			AllowCredentials: true,
			MaxAge:           12 * time.Hour,
		}))
	} else {
		log.Println("CORS_ALLOWED_ORIGINS is empty: cross-origin browser requests are disabled")
	}
	if rdb != nil {
		preAuthLimit := middleware.RateLimit(rdb, "api", 1200, time.Minute, true)
		r.Use(func(c *gin.Context) {
			if strings.HasPrefix(c.Request.URL.Path, "/api/v1/") {
				preAuthLimit(c)
			} else {
				c.Next()
			}
		})
	}
	// Reject oversized JSON before any handler or remote authentication.
	r.Use(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") && c.Request.Body != nil {
			body, err := io.ReadAll(io.LimitReader(c.Request.Body, 16*1024+1))
			if err != nil {
				c.AbortWithStatus(http.StatusBadRequest)
				return
			}
			if len(body) > 16*1024 {
				c.AbortWithStatusJSON(http.StatusRequestEntityTooLarge, gin.H{"error": "request body too large"})
				return
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(body))
		}
		c.Next()
	})
	r.Use(middleware.AuthMiddleware(cfg.JWTSecret, func(ctx context.Context, id uint) (uint, error) {
		if svc.User == nil {
			return 0, errors.New("user service unavailable")
		}
		return svc.User.SessionVersion(ctx, id)
	}, func(ctx context.Context, token string) error {
		if svc.User == nil {
			return errors.New("user service unavailable")
		}
		err := svc.User.ValidateFirebaseSession(ctx, token)
		if errors.Is(err, service.ErrInvalidOAuthToken) || errors.Is(err, service.ErrOAuthNoEmail) || errors.Is(err, service.ErrOAuthEmailNeedsVerification) {
			return middleware.ErrInvalidSession
		}
		return err
	}))

	userHandler := handle.NewUserHandler(svc.User)

	urlHandler := handle.NewURLHandler(svc.URL, cfg.PublicBaseURL)

	// Serve the frontend on the same origin when a build is configured, so UI,
	// API and short links share one domain.
	if cfg.StaticDir != "" {
		spa, err := web.New(cfg.StaticDir, cfg.PublicBaseURL)
		if err != nil {
			log.Fatalf("STATIC_DIR: %v", err)
		}
		if cfg.PublicBaseURL == "" {
			log.Print("PUBLIC_BASE_URL missing: canonical URLs, robots.txt and sitemap.xml disabled")
		}
		urlHandler.WithNotFound(spa.Handle)
		if deployID := config.GetConfigOptional("DEPLOY_ID", ""); deployID != "" {
			r.Use(func(c *gin.Context) { c.Header("X-TinyR-Deploy", deployID); c.Next() })
		}
		r.NoRoute(spa.Handle)
		for _, path := range []string{"/robots.txt", "/sitemap.xml"} {
			r.GET(path, spa.Handle)
			r.HEAD(path, spa.Handle)
		}
		log.Printf("serving frontend from %s", cfg.StaticDir)
	}

	limit := func(name string, n int64) gin.HandlerFunc {
		return middleware.RateLimit(rdb, name, n, time.Minute)
	}

	apiV1 := r.Group("/api/v1")
	{
		authRoutes := apiV1.Group("/auth")
		{
			authRoutes.POST("/oauth", limit("oauth", 120), userHandler.OAuthLogin)
			// Public settings the UI needs to start "Sign in with Google", so they are
			// configured once, here, instead of being baked into the UI build.
			authRoutes.GET("/providers", func(c *gin.Context) {
				c.Header("Cache-Control", "no-cache") // config changes must show up on the next page load
				if cfg.FirebaseProjectID == "" || cfg.FirebaseAPIKey == "" || cfg.FirebaseAuthDomain == "" {
					c.JSON(http.StatusOK, gin.H{"google": nil})
					return
				}
				c.JSON(http.StatusOK, gin.H{"google": gin.H{"projectId": cfg.FirebaseProjectID, "apiKey": cfg.FirebaseAPIKey, "authDomain": cfg.FirebaseAuthDomain}})
			})
		}

		apiV1.POST("/shorten", limit("shorten", 30), urlHandler.Shorten)

		privateRoutes := apiV1.Group("/links")
		privateRoutes.Use(middleware.RequireAuth(true))
		if rdb != nil {
			privateRoutes.Use(middleware.RateLimit(rdb, "user-read", 240, time.Minute))
		}
		{
			privateRoutes.GET("", urlHandler.GetMyLinks)
			privateRoutes.GET("/", urlHandler.GetMyLinks)
			privateRoutes.PATCH("/:code", limit("update", 30), urlHandler.UpdateLink)
			privateRoutes.DELETE("/:code", urlHandler.DeleteLink)
			privateRoutes.GET("/:code/stats", urlHandler.Stats)
		}
	}

	// Catch-all route for short code resolution (must be last)
	r.GET("/:code", urlHandler.Resolve)
	r.HEAD("/:code", urlHandler.Resolve)
	return r
}
