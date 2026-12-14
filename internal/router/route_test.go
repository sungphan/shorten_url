package router

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/gin-gonic/gin"
	"github.com/sung2708/shorten_url/internal/config"
	"github.com/sung2708/shorten_url/internal/model"
	"github.com/sung2708/shorten_url/internal/service"
)

type stubURL struct{ service.UrlService }

func (stubURL) Resolve(_ context.Context, code string) (string, error) {
	if code == "abc1234" {
		return "https://example.com/target", nil
	}
	if code == "expired" {
		return "", service.ErrLinkExpired
	}
	return "", service.ErrNotFound
}

func (stubURL) FindByUserID(context.Context, uint) ([]*model.URL, error) { return nil, nil }
func (s stubURL) ResolveWithoutClick(ctx context.Context, code string) (string, error) {
	return s.Resolve(ctx, code)
}

// Same-origin setup: the router serves the frontend, the API and short links.
func TestSameOriginRouting(t *testing.T) {
	t.Setenv("DEPLOY_ID", "test-build")
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "assets"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "favicon.svg"), []byte("<svg/>"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "assets", "index-x.js"), []byte("js"), 0o644))

	gin.SetMode(gin.TestMode)
	cfg := &config.Config{JWTSecret: "s", PublicBaseURL: "https://example.com", StaticDir: dir, TrustedProxies: []string{"127.0.0.1"}}
	r := Setup(cfg, &Services{URL: stubURL{}}, nil)

	cases := []struct {
		path     string
		code     int
		body     string
		location string
	}{
		{"/", 200, "app", ""},
		{"/robots.txt", 200, "Sitemap: https://example.com/sitemap.xml", ""},
		{"/sitemap.xml", 200, "<loc>https://example.com/</loc>", ""},
		{"/auth", 200, "app", ""},
		{"/verify", 200, "app", ""},
		{"/favicon.svg", 200, "<svg/>", ""},
		{"/assets/index-x.js", 200, "js", ""},
		{"/abc1234", 302, "", "https://example.com/target"},
		{"/nosuchcode", 404, "app", ""}, // the UI shows its "not found" page
		{"/expired", 404, "app", ""},
		{"/api/v1/unknown", 404, `"error"`, ""},
		{"/api/v1/links/", 401, "login required", ""},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, c.path, nil))
		if w.Header().Get("X-TinyR-Deploy") != "test-build" || w.Code != c.code || !strings.Contains(w.Body.String(), c.body) || w.Header().Get("Location") != c.location {
			t.Errorf("GET %s: got %d %q location=%q", c.path, w.Code, w.Body.String(), w.Header().Get("Location"))
		}
	}
}

func TestHeadShortLinks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := Setup(&config.Config{StaticDir: dir}, &Services{URL: stubURL{}}, nil)
	for _, tc := range []struct {
		code     string
		status   int
		location string
	}{
		{"abc1234", 302, "https://example.com/target"}, {"missing", 404, ""}, {"expired", 404, ""},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodHead, "/"+tc.code, nil))
		if w.Code != tc.status || w.Header().Get("Location") != tc.location || w.Body.Len() != 0 {
			t.Errorf("HEAD %s: %d %q %q", tc.code, w.Code, w.Header().Get("Location"), w.Body.String())
		}
	}
}

func TestAuthProvidersHidesGoogleWhenUnset(t *testing.T) {
	r := Setup(&config.Config{}, &Services{}, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/auth/providers", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"google":null`) {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestStagingNoIndexKeepsDirectRedirect(t *testing.T) {
	t.Setenv("SEO_NOINDEX", "true")
	r := Setup(&config.Config{}, &Services{URL: stubURL{}}, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/abc1234", nil))
	if w.Code != http.StatusFound || w.Header().Get("Location") != "https://example.com/target" || !strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("unexpected staging redirect: %d %v", w.Code, w.Header())
	}
}

func TestDefaultDoesNotTrustForwardedIP(t *testing.T) {
	r := Setup(&config.Config{}, &Services{}, nil)
	r.GET("/test-client-ip", func(c *gin.Context) { c.String(200, c.ClientIP()) })
	req := httptest.NewRequest(http.MethodGet, "/test-client-ip", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Body.String() != "192.0.2.10" {
		t.Fatalf("trusted spoofed IP: %s", w.Body.String())
	}
}

func TestLegacyPasswordRoutesAreUnavailable(t *testing.T) {
	r := Setup(&config.Config{}, &Services{}, nil)
	for _, path := range []string{"/api/v1/auth/register", "/api/v1/auth/login", "/api/v1/auth/verify-code", "/api/v1/auth/resend-code", "/api/v1/auth/forgot-password", "/api/v1/auth/reset-password"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s: got %d", path, w.Code)
		}
	}
}

func TestOversizedAPIBodyRejected(t *testing.T) {
	r := Setup(&config.Config{}, &Services{}, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oauth", strings.NewReader(strings.Repeat("x", 16*1024+1)))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("got %d", w.Code)
	}
}

func TestPreAuthLimitFailsClosedWhenRedisUnavailable(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 50 * time.Millisecond, MaxRetries: -1})
	defer rdb.Close()
	r := Setup(&config.Config{}, &Services{}, rdb)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oauth", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer invalid")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d", w.Code)
	}
}

type observedBody struct{ reads int }

func (b *observedBody) Read([]byte) (int, error) { b.reads++; return 0, io.EOF }
func (b *observedBody) Close() error             { return nil }
func TestPreAuthLimitRunsBeforeReadingBody(t *testing.T) {
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 50 * time.Millisecond, MaxRetries: -1})
	defer rdb.Close()
	r := Setup(&config.Config{}, &Services{}, rdb)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/oauth", nil)
	body := &observedBody{}
	req.Body = body
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable || body.reads != 0 {
		t.Fatalf("status=%d reads=%d", w.Code, body.reads)
	}
}

func TestClientIPHeaderFromPlatform(t *testing.T) {
	r := Setup(&config.Config{ClientIPHeader: "CF-Connecting-IP"}, &Services{}, nil)
	r.GET("/test-client-ip", func(c *gin.Context) { c.String(200, c.ClientIP()) })
	req := httptest.NewRequest(http.MethodGet, "/test-client-ip", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	req.Header.Set("X-Forwarded-For", "198.51.100.1")
	req.Header.Set("CF-Connecting-IP", "203.0.113.9")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Body.String() != "203.0.113.9" {
		t.Fatalf("client IP = %s, want the platform header", w.Body.String())
	}
}
