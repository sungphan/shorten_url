// Package web serves the built frontend (a single-page app) from the same origin
// as the API, so the UI, the API and the short links share one domain.
package web

import (
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"

	"github.com/gin-gonic/gin"
)

const indexFile = "index.html"

type SPA struct {
	fsys fs.FS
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
	if name, ok := s.file(p); ok {
		s.serve(c, name)
		return
	}
	// Missing assets are real 404s; anything else is a page of the app.
	if strings.HasPrefix(p, "/assets/") {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	s.serve(c, indexFile)
}
