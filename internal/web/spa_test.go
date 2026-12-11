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
		"index.html":          {Data: []byte("<html>app</html>")},
		"favicon.svg":         {Data: []byte("<svg/>")},
		"assets/index-abc.js": {Data: []byte("console.log(1)")},
	})
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.NoRoute(spa.Handle)
	return r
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
		{"GET", "/some/deep/page", 200, "app", "no-cache"},
		{"GET", "/favicon.svg", 200, "<svg/>", "no-cache"},
		{"GET", "/assets/index-abc.js", 200, "console.log(1)", "immutable"},
		{"GET", "/assets/missing.js", 404, "", ""},
		{"GET", "/assets", 200, "app", "no-cache"},
		{"GET", "/../../etc/passwd", 400, "invalid URL path", ""}, // rejected by http.ServeFileFS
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
	if _, err := NewFS(fstest.MapFS{}); err == nil {
		t.Fatal("expected error without index.html")
	}
}
