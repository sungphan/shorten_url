// Package web serves the built frontend (a single-page app) from the same origin
// as the API, so the UI, the API and the short links share one domain.
package web

import (
	"bytes"
	"encoding/json"
	"errors"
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
	fsys            fs.FS
	homes           map[string][]byte
	robots, sitemap string
}

func New(dir, base string) (*SPA, error) {
	return NewFS(os.DirFS(dir), base)
}

func NewFS(fsys fs.FS, base string) (*SPA, error) {
	shell, err := fs.ReadFile(fsys, indexFile)
	if err != nil {
		return nil, fmt.Errorf("frontend build has no %s: %w", indexFile, err)
	}
	s := &SPA{fsys: fsys, homes: map[string][]byte{}}
	for _, lang := range []string{"vi", "en"} {
		page, err := fs.ReadFile(fsys, "home-"+lang+".html")
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		s.homes[lang] = page
	}
	if len(s.homes) == 1 {
		return nil, fmt.Errorf("incomplete localized homepage build")
	}
	localized := len(s.homes) == 2
	if !localized {
		s.homes["vi"] = shell
	}
	if base == "" {
		return s, nil
	}
	for lang, page := range s.homes {
		s.homes[lang] = homepage(page, base, lang, localized)
	}
	s.robots = "User-agent: *\nAllow: /\nSitemap: " + base + "/sitemap.xml\n"
	home := html.EscapeString(base) + "/"
	s.sitemap = `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>` + home + `</loc></url>`
	if localized {
		s.sitemap += "<url><loc>" + home + "?lang=en</loc></url>"
	}
	s.sitemap += "</urlset>"
	return s, nil
}

func homepage(index []byte, base, lang string, localized bool) []byte {
	suffix := ""
	if lang == "en" {
		suffix = "?lang=en"
	}
	origin := html.EscapeString(base)
	start, end := bytes.Index(index, []byte("<!-- seo-image-start -->")), bytes.Index(index, []byte("<!-- seo-image-end -->"))
	if start >= 0 && end > start {
		image := `<meta property="og:image" content="` + origin + `/og-image.jpg" /><meta property="og:image:width" content="1200" /><meta property="og:image:height" content="630" />`
		index = append(append(index[:start:start], []byte(image)...), index[end+len("<!-- seo-image-end -->"):]...)
	}
	home := origin + "/"
	canonical := home + suffix
	metadata := `<link rel="canonical" href="` + canonical + `" /><meta property="og:url" content="` + canonical + `" />`
	if localized {
		metadata += `<link rel="alternate" hreflang="vi" href="` + home + `" /><link rel="alternate" hreflang="en" href="` + home + `?lang=en" />`
		schema, _ := json.Marshal(map[string]any{
			"@context": "https://schema.org",
			"@graph": []map[string]string{
				{"@type": "WebSite", "name": "TinyR", "url": base + "/"},
				{"@type": "WebApplication", "name": "TinyR", "url": base + "/" + suffix, "inLanguage": lang, "applicationCategory": "UtilitiesApplication", "operatingSystem": "Web"},
			},
		})
		metadata += `<script type="application/ld+json" data-home-schema>` + string(schema) + `</script>`
	}
	index = bytes.Replace(index, []byte("</head>"), []byte(metadata+"</head>"), 1)
	return index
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
	if p == "/home-en.html" || p == "/home-vi.html" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	if s.robots != "" && (p == "/robots.txt" || p == "/sitemap.xml") {
		body, contentType := s.robots, "text/plain; charset=utf-8"
		if p == "/sitemap.xml" {
			body, contentType = s.sitemap, "application/xml; charset=utf-8"
		}
		c.Header("Content-Type", contentType)
		http.ServeContent(c.Writer, c.Request, p, time.Time{}, strings.NewReader(body))
		return
	}
	if p == "/" {
		index := s.homes["vi"]
		if c.Query("lang") == "en" && s.homes["en"] != nil {
			index = s.homes["en"]
		}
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
	if page == "/auth" || page == "/verify" || page == "/forgot-password" || page == "/links" {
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
