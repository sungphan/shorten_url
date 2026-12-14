package web

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func newRouter(t *testing.T) *gin.Engine {
	t.Helper()
	spa, err := NewFS(fstest.MapFS{
		"index.html":          {Data: []byte(`<html><head><!-- seo-image-start --><meta property="og:image" content="https://old.example/og-image.jpg" /><meta property="og:image:width" content="1200" /><!-- seo-image-end --></head>app</html>`)},
		"favicon.svg":         {Data: []byte("<svg/>")},
		"assets/index-abc.js": {Data: []byte("console.log(1)")},
	}, "https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.NoRoute(spa.Handle)
	return r
}

func TestHomepageMetadataAndPrivatePages(t *testing.T) {
	r := newRouter(t)
	home := get(r, "GET", "/")
	for _, want := range []string{`rel="canonical" href="https://example.com/"`, `property="og:image" content="https://example.com/og-image.jpg"`} {
		if !strings.Contains(home.Body.String(), want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(home.Body.String(), "old.example") || strings.Index(home.Body.String(), `property="og:image"`) > strings.Index(home.Body.String(), `property="og:image:width"`) {
		t.Error("preview image origin or metadata order is wrong")
	}
	for _, p := range []string{"/auth", "/auth/", "/verify/", "/forgot-password/", "/links"} {
		w := get(r, "GET", p)
		if w.Header().Get("X-Robots-Tag") != "noindex" {
			t.Errorf("%s must not be indexed", p)
		}
		if strings.Contains(w.Body.String(), `rel="canonical"`) {
			t.Errorf("%s has homepage canonical", p)
		}
	}
	if w := get(r, "HEAD", "/"); w.Code != 200 || w.Body.Len() != 0 {
		t.Error("HEAD homepage failed")
	}
}

func get(r *gin.Engine, method, p string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, p, nil))
	return w
}

func TestSPA(t *testing.T) {
	r := newRouter(t)
	cases := []struct {
		method, path string
		code         int
		body         string
		cache        string
	}{
		{"GET", "/", 200, "app", "no-cache"},
		{"GET", "/auth", 200, "app", "no-cache"},
		{"GET", "/some/deep/page", 404, "app", "no-cache"},
		{"GET", "/favicon.svg", 200, "<svg/>", "no-cache"},
		{"GET", "/assets/index-abc.js", 200, "console.log(1)", "immutable"},
		{"GET", "/assets/missing.js", 404, "", ""},
		{"GET", "/assets", 404, "app", "no-cache"},
		{"GET", "/../../etc/passwd", 404, "app", "no-cache"},
		{"GET", "/api/v1/nope", 404, `"error"`, ""},
		{"POST", "/whatever", 404, `"error"`, ""},
	}
	for _, c := range cases {
		w := get(r, c.method, c.path)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.body) || !strings.Contains(w.Header().Get("Cache-Control"), c.cache) {
			t.Errorf("%s %s: got %d %q cache=%q", c.method, c.path, w.Code, w.Body.String(), w.Header().Get("Cache-Control"))
		}
	}
}

func TestNewRequiresIndex(t *testing.T) {
	if _, err := NewFS(fstest.MapFS{}, ""); err == nil {
		t.Fatal("expected error without index.html")
	}
}

func TestLocalizedHome(t *testing.T) {
	spa, err := NewFS(fstest.MapFS{
		"index.html":   {Data: []byte("shell")},
		"home-vi.html": {Data: []byte("<head></head>Rút gọn link")},
		"home-en.html": {Data: []byte("<head></head>Shorten a URL")},
	}, "https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	r.NoRoute(spa.Handle)
	for suffix, title := range map[string]string{"": "Rút gọn link", "?lang=en": "Shorten a URL"} {
		body := get(r, "GET", "/"+suffix).Body.String()
		for _, want := range []string{title, `rel="canonical" href="https://example.com/` + suffix + `"`, `hreflang="vi"`, `hreflang="en"`, "WebSite", "WebApplication"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s missing %s", suffix, want)
			}
		}
	}
	sitemap := get(r, "GET", "/sitemap.xml").Body.String()
	if strings.Count(sitemap, "<loc>") != 2 || !strings.Contains(sitemap, "https://example.com/?lang=en") {
		t.Error(sitemap)
	}
	for _, url := range []string{"/robots.txt", "/sitemap.xml", "/?lang=en"} {
		if w := get(r, "HEAD", url); w.Code != 200 || w.Body.Len() != 0 {
			t.Error(url)
		}
	}
}

func TestHomeBuildIsCompleteAndCached(t *testing.T) {
	files := fstest.MapFS{
		"index.html":   {Data: []byte("shell")},
		"home-vi.html": {Data: []byte("Vietnamese")},
	}
	if _, err := NewFS(files, ""); err == nil {
		t.Fatal("accepted a missing English page")
	}
	files["home-en.html"] = &fstest.MapFile{Data: []byte("English")}
	spa, err := NewFS(files, "")
	if err != nil {
		t.Fatal(err)
	}
	delete(files, "home-vi.html")
	delete(files, "home-en.html")
	r := gin.New()
	r.NoRoute(spa.Handle)
	for path, want := range map[string]string{"/": "Vietnamese", "/?lang=en": "English", "/?lang=other": "Vietnamese"} {
		if got := get(r, "GET", path).Body.String(); got != want {
			t.Errorf("%s: %s", path, got)
		}
	}
}
