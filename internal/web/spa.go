// Package web serves the built frontend (a single-page app) from the same origin
// as the API, so the UI, the API and the short links share one domain.
package web

import (
	"bytes"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const indexFile = "index.html"

type SPA struct {
	fsys          fs.FS
	publicBaseURL string
}

// WithPublicBaseURL sets the configured public origin for homepage metadata.
func (s *SPA) WithPublicBaseURL(origin string) *SPA {
	s.publicBaseURL = origin
	return s
}

// New serves the frontend build found in dir (the output of `vite build`).
func New(dir string) (*SPA, error) {
	return NewFS(os.DirFS(dir))
}

func NewFS(fsys fs.FS) (*SPA, error) {
	if _, err := fs.Stat(fsys, indexFile); err != nil {
		return nil, fmt.Errorf("frontend build has no %s: %w", indexFile, err)
	}
	return &SPA{fsys: fsys}, nil
}

// file returns the name of a regular file in the build matching urlPath, if any.
func (s *SPA) file(urlPath string) (string, bool) {
	name := strings.TrimPrefix(path.Clean("/"+urlPath), "/")
	if name == "" || !fs.ValidPath(name) {
		return "", false
	}
	info, err := fs.Stat(s.fsys, name)
	if err != nil || info.IsDir() {
		return "", false
	}
	return name, true
}

func (s *SPA) serve(c *gin.Context, name string) {
	if strings.HasPrefix(name, "assets/") {
		// Vite puts a content hash in these file names, so they never change.
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		c.Header("Cache-Control", "no-cache")
	}
	http.ServeFileFS(c.Writer, c.Request, s.fsys, name)
	c.Abort()
}

// Handle serves a static file for the request path, or index.html so the
// frontend router can render the page. API paths get a JSON 404 instead.
func (s *SPA) Handle(c *gin.Context) {
	p := c.Request.URL.Path
	if p == "/api" || strings.HasPrefix(p, "/api/") {
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	page := strings.ToLower(strings.TrimRight(p, "/"))
	if page == "/auth" || page == "/verify" || page == "/forgot-password" || page == "/links" || strings.HasPrefix(page, "/links/") {
		c.Header("X-Robots-Tag", "noindex")
	}
	if p == "/" && s.publicBaseURL != "" {
		index, err := fs.ReadFile(s.fsys, indexFile)
		if err != nil {
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}
		origin := html.EscapeString(s.publicBaseURL)
		start, end := bytes.Index(index, []byte("<!-- seo-image-start -->")), bytes.Index(index, []byte("<!-- seo-image-end -->"))
		if start >= 0 && end > start {
			image := `<meta property="og:image" content="` + origin + `/og-image.jpg" /><meta property="og:image:width" content="1200" /><meta property="og:image:height" content="630" />`
			index = append(append(index[:start:start], []byte(image)...), index[end+len("<!-- seo-image-end -->"):]...)
		}
		metadata := `<link rel="canonical" href="` + origin + `/" /><meta property="og:url" content="` + origin + `/" />`
		index = bytes.Replace(index, []byte("</head>"), []byte(metadata+"</head>"), 1)
		c.Header("Cache-Control", "no-cache")
		c.Header("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(c.Writer, c.Request, indexFile, time.Time{}, bytes.NewReader(index))
		c.Abort()
		return
	}
	if name, ok := s.file(p); ok {
		s.serve(c, name)
		return
	}
	// Missing assets are real 404s.
	if strings.HasPrefix(p, "/assets/") {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if p == "/" || page == "/auth" || page == "/verify" || page == "/forgot-password" || page == "/links" {
		s.serve(c, indexFile)
		return
	}
	index, err := fs.ReadFile(s.fsys, indexFile)
	if err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)
		return
	}
	c.Header("Cache-Control", "no-cache")
	if c.Request.Method == http.MethodHead {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Data(http.StatusNotFound, "text/html; charset=utf-8", index)
	c.Abort()
}
