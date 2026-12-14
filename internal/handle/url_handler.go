package handle

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sung2708/shorten_url/internal/middleware"
	"github.com/sung2708/shorten_url/internal/model"
	"github.com/sung2708/shorten_url/internal/repository"
	"github.com/sung2708/shorten_url/internal/service"
)

type URLHandleImpl struct {
	urlService service.UrlService
	// publicBaseURL, when set, is the origin short links are built on.
	publicBaseURL string
	// notFound, when set, handles paths that are not short codes (e.g. frontend pages).
	notFound gin.HandlerFunc
}

// WithNotFound sets the handler for /:code paths that are not short links.
func (handler *URLHandleImpl) WithNotFound(h gin.HandlerFunc) *URLHandleImpl {
	handler.notFound = h
	return handler
}

type NewURLRequest struct {
	URL   string `json:"url" binding:"required"`
	Alias string `json:"alias" binding:"max=32"`
	// ExpiresAt is an RFC 3339 time, e.g. "2026-12-31T23:59:00+07:00".
	ExpiresAt *time.Time `json:"expires_at"`
}

// optionalTime tells a missing JSON field (Set false) from an explicit null
// (Set true, Value nil).
type optionalTime struct {
	Set   bool
	Value *time.Time
}

func (o *optionalTime) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Value = nil
		return nil
	}
	var t time.Time
	if err := json.Unmarshal(b, &t); err != nil {
		return err
	}
	o.Value = &t
	return nil
}

// UpdateURLRequest is the body of PATCH /api/v1/links/:code. Omitted fields are
// kept; "expires_at": null removes the expiry.
type UpdateURLRequest struct {
	URL       *string      `json:"url" binding:"omitempty,max=2048"`
	Alias     *string      `json:"alias" binding:"omitempty,max=32"`
	ExpiresAt optionalTime `json:"expires_at"`
}

// LinkResponse describes one link in API responses.
type LinkResponse struct {
	ID         uint       `json:"id,string"`
	ShortCode  string     `json:"short_code"`
	ShortURL   string     `json:"short_url"`
	LongURL    string     `json:"long_url"`
	ClickCount int        `json:"click_count"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	Expired    bool       `json:"expired"`
}

func NewURLHandler(service service.UrlService, publicBaseURL string) *URLHandleImpl {
	return &URLHandleImpl{urlService: service, publicBaseURL: strings.TrimRight(publicBaseURL, "/")}
}

// shortLink builds the public short link for code.
func (handler *URLHandleImpl) shortLink(requestHost, code string) string {
	if handler.publicBaseURL != "" {
		return handler.publicBaseURL + "/" + code
	}
	return requestHost + "/" + code
}

func (handler *URLHandleImpl) Shorten(ctx *gin.Context) {
	var req NewURLRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		respondBindError(ctx, err)
		return
	}

	var userID *uint
	if id, ok := middleware.UserID(ctx); ok && middleware.Verified(ctx) {
		userID = &id
	}

	host := requestHost(ctx)
	url, err := handler.urlService.Shorten(ctx.Request.Context(), service.ShortenInput{
		URL: req.URL, UserID: userID, SelfHost: host, Alias: req.Alias, ExpiresAt: req.ExpiresAt,
	})
	if err != nil {
		respondError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"url":        handler.shortLink(host, url.ShortCode),
		"longURL":    url.LongURL,
		"expires_at": url.ExpiresAt,
		"link":       handler.linkResponse(host, url),
	})
}

func requestHost(ctx *gin.Context) string {
	return strings.TrimPrefix(ctx.Request.Host, "www.")
}

func (handler *URLHandleImpl) linkResponse(host string, l *model.URL) LinkResponse {
	return LinkResponse{
		ID:         l.ID,
		ShortCode:  l.ShortCode,
		ShortURL:   handler.shortLink(host, l.ShortCode),
		LongURL:    l.LongURL,
		ClickCount: l.ClickCount,
		CreatedAt:  l.CreatedAt,
		ExpiresAt:  l.ExpiresAt,
		Expired:    l.Expired(time.Now()),
	}
}

func (handler *URLHandleImpl) Resolve(ctx *gin.Context) {
	resolve := handler.urlService.Resolve
	if ctx.Request.Method == http.MethodHead {
		resolve = handler.urlService.ResolveWithoutClick
	}
	longURL, err := resolve(ctx.Request.Context(), ctx.Param("code"))
	if err != nil {
		if (errors.Is(err, service.ErrNotFound) || errors.Is(err, service.ErrLinkExpired)) && handler.notFound != nil {
			// Not a live short link: let the frontend serve the page (e.g. /auth,
			// or its "link not found" page).
			handler.notFound(ctx)
			return
		}
		respondError(ctx, err)
		return
	}
	// 302 + no caching so every click is counted and deleted links stop working.
	ctx.Header("Cache-Control", "private, max-age=0")
	ctx.Redirect(http.StatusFound, longURL)
}

// GetMyLinks handles GET /api/v1/links?q=&sort=newest|oldest|clicks&page=1&page_size=20.
func (handler *URLHandleImpl) GetMyLinks(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "login required"})
		return
	}
	page, pageSize := 0, 0
	if raw := ctx.Query("page"); raw != "" {
		var err error
		if page, err = strconv.Atoi(raw); err != nil {
			ctx.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "invalid page"})
			return
		}
	}
	if raw := ctx.Query("page_size"); raw != "" {
		var err error
		if pageSize, err = strconv.Atoi(raw); err != nil {
			ctx.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "invalid page size"})
			return
		}
	}
	result, err := handler.urlService.ListLinks(ctx.Request.Context(), userID,
		ctx.Query("q"), repository.LinkSort(ctx.Query("sort")), page, pageSize)
	if err != nil {
		respondError(ctx, err)
		return
	}

	host := requestHost(ctx)
	out := make([]LinkResponse, 0, len(result.Links))
	for _, l := range result.Links {
		out = append(out, handler.linkResponse(host, l))
	}
	ctx.JSON(http.StatusOK, gin.H{
		"links":     out,
		"total":     result.Total,
		"page":      result.Page,
		"page_size": result.PageSize,
	})
}

func requestedLinkID(ctx *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(ctx.Query("id"), 10, strconv.IntSize)
	if err != nil || id == 0 {
		ctx.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "invalid link id"})
		return 0, false
	}
	return uint(id), true
}

func (handler *URLHandleImpl) UpdateLink(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "login required"})
		return
	}
	linkID, ok := requestedLinkID(ctx)
	if !ok {
		return
	}
	var req UpdateURLRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		respondBindError(ctx, err)
		return
	}

	host := requestHost(ctx)
	link, err := handler.urlService.UpdateLink(ctx.Request.Context(), ctx.Param("code"), userID, service.UpdateInput{
		LinkID: linkID,
		URL:    req.URL, Alias: req.Alias, SelfHost: host,
		SetExpiry: req.ExpiresAt.Set, ExpiresAt: req.ExpiresAt.Value,
	})
	if err != nil {
		respondError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"link": handler.linkResponse(host, link)})
}

// Stats handles GET /api/v1/links/:code/stats?id=42&days=30.
func (handler *URLHandleImpl) Stats(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "login required"})
		return
	}
	linkID, ok := requestedLinkID(ctx)
	if !ok {
		return
	}
	days, err := strconv.Atoi(ctx.DefaultQuery("days", "30"))
	if err != nil {
		days = 30
	}
	stats, err := handler.urlService.Stats(ctx.Request.Context(), ctx.Param("code"), userID, days)
	if err != nil {
		respondError(ctx, err)
		return
	}

	if stats.Link.ID != linkID {
		respondError(ctx, service.ErrNotFound)
		return
	}
	type day struct {
		Date   string `json:"date"`
		Clicks int    `json:"clicks"`
	}
	out := make([]day, len(stats.Days))
	for i, d := range stats.Days {
		out[i] = day{Date: d.Day.Format(time.DateOnly), Clicks: d.Count}
	}
	ctx.JSON(http.StatusOK, gin.H{
		"link":         handler.linkResponse(requestHost(ctx), stats.Link),
		"days":         out,
		"period_total": stats.Total,
	})
}

func (handler *URLHandleImpl) DeleteLink(ctx *gin.Context) {
	userID, ok := middleware.UserID(ctx)
	if !ok {
		ctx.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "login required"})
		return
	}
	linkID, ok := requestedLinkID(ctx)
	if !ok {
		return
	}
	if err := handler.urlService.DeleteLink(ctx.Request.Context(), ctx.Param("code"), userID, linkID); err != nil {
		respondError(ctx, err)
		return
	}
	ctx.Status(http.StatusNoContent)
}
