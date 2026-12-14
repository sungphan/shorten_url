package handle

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/sung2708/shorten_url/internal/model"
	"github.com/sung2708/shorten_url/internal/repository"
	"github.com/sung2708/shorten_url/internal/service"
)

type stubURLService struct {
	// lastUpdate records the input of the last UpdateLink call.
	lastUpdate *service.UpdateInput
}

func (stubURLService) Shorten(_ context.Context, in service.ShortenInput) (*model.URL, error) {
	return &model.URL{ShortCode: "abc1234", LongURL: "https://" + in.URL}, nil
}
func (stubURLService) Resolve(context.Context, string) (string, error)             { return "", nil }
func (stubURLService) ResolveWithoutClick(context.Context, string) (string, error) { return "", nil }
func (stubURLService) ListLinks(context.Context, uint, string, repository.LinkSort, int, int) (*service.LinkPage, error) {
	link := &model.URL{ShortCode: "abc1234", LongURL: "https://example.com", ClickCount: 3}
	link.ID = 42
	return &service.LinkPage{
		Links: []*model.URL{link},
		Total: 1, Page: 1, PageSize: 20,
	}, nil
}
func (s stubURLService) UpdateLink(_ context.Context, code string, _ uint, in service.UpdateInput) (*model.URL, error) {
	*s.lastUpdate = in
	return &model.URL{ShortCode: code, LongURL: "https://example.com", ExpiresAt: in.ExpiresAt}, nil
}
func (stubURLService) DeleteLink(context.Context, string, uint, uint) error { return nil }
func (stubURLService) Stats(context.Context, string, uint, int) (*service.LinkStats, error) {
	link := &model.URL{ShortCode: "shop"}
	link.ID = 42
	return &service.LinkStats{Link: link}, nil
}

func shorten(t *testing.T, h *URLHandleImpl, body string) (int, map[string]string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/shorten", h.Shorten)
	req := httptest.NewRequest(http.MethodPost, "/shorten", bytes.NewBufferString(body))
	req.Host = "api.tinyr.site"
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestShortenUsesPublicBaseURL(t *testing.T) {
	code, out := shorten(t, NewURLHandler(stubURLService{}, "https://tinyr.site/"), `{"url":"example.com"}`)
	if code != 200 || out["url"] != "https://tinyr.site/abc1234" {
		t.Fatalf("got %d %v", code, out)
	}
}

func TestShortenFallsBackToRequestHost(t *testing.T) {
	code, out := shorten(t, NewURLHandler(stubURLService{}, ""), `{"url":"example.com"}`)
	if code != 200 || out["url"] != "api.tinyr.site/abc1234" {
		t.Fatalf("got %d %v", code, out)
	}
}

func TestBindErrorsAreReadable(t *testing.T) {
	code, out := shorten(t, NewURLHandler(stubURLService{}, ""), `{}`)
	if code != 400 || out["error"] != "url is required" {
		t.Fatalf("got %d %v", code, out)
	}
	code, out = shorten(t, NewURLHandler(stubURLService{}, ""), `not json`)
	if code != 400 || out["error"] != "invalid request body" {
		t.Fatalf("got %d %v", code, out)
	}
}

func TestGetMyLinksIncludesShortURL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/links", func(c *gin.Context) { c.Set("user_id", uint(1)) }, NewURLHandler(stubURLService{}, "https://tinyr.net").GetMyLinks)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/links", nil))
	var out struct {
		Links []map[string]any `json:"links"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if w.Code != 200 || len(out.Links) != 1 || out.Links[0]["short_url"] != "https://tinyr.net/abc1234" ||
		out.Links[0]["id"] != "42" || out.Links[0]["click_count"] != float64(3) || out.Links[0]["user_id"] != nil {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
}

func TestGetMyLinksRejectsInvalidPagination(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/links", func(c *gin.Context) { c.Set("user_id", uint(1)) }, NewURLHandler(stubURLService{}, "").GetMyLinks)
	for _, query := range []string{"page=-999999999999999999999999", "page=999999999999999999999999", "page=abc", "page_size=999999999999999999999999"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/links?"+query, nil))
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: got %d", query, w.Code)
		}
	}
}

func TestUpdateLinkExpiryNullVersMissing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		body    string
		wantSet bool
		wantNil bool
	}{
		{`{"url":"example.com"}`, false, true},
		{`{"expires_at":null}`, true, true},
		{`{"expires_at":"2030-01-02T03:04:05Z"}`, true, false},
	}
	for _, c := range cases {
		var got service.UpdateInput
		h := NewURLHandler(stubURLService{lastUpdate: &got}, "")
		r := gin.New()
		r.PATCH("/links/:code", func(ctx *gin.Context) { ctx.Set("user_id", uint(1)) }, h.UpdateLink)
		req := httptest.NewRequest(http.MethodPatch, "/links/abc1234?id=42", bytes.NewBufferString(c.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != 200 || got.LinkID != 42 || got.SetExpiry != c.wantSet || (got.ExpiresAt == nil) != c.wantNil {
			t.Errorf("%s: %d %s, got %+v", c.body, w.Code, w.Body.String(), got)
		}
	}
}

type captureShorten struct {
	stubURLService
	input *service.ShortenInput
}

func (s captureShorten) Shorten(_ context.Context, in service.ShortenInput) (*model.URL, error) {
	*s.input = in
	return &model.URL{ShortCode: "abc1234", LongURL: in.URL}, nil
}
func TestUnverifiedTokenCannotCreateOwnedLink(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, verified := range []bool{false, true} {
		t.Run(fmt.Sprint(verified), func(t *testing.T) {
			var in service.ShortenInput
			handler := NewURLHandler(captureShorten{input: &in}, "https://short.example")
			r := gin.New()
			r.POST("/shorten", func(c *gin.Context) { c.Set("user_id", uint(42)); c.Set("is_verified", verified) }, handler.Shorten)
			req := httptest.NewRequest(http.MethodPost, "/shorten", bytes.NewBufferString(`{"url":"https://example.com"}`))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != 200 || (in.UserID != nil) != verified {
				t.Fatalf("status=%d input=%+v", w.Code, in)
			}
		})
	}
}

func TestMutationsRequireLinkID(t *testing.T) {
	h := NewURLHandler(stubURLService{}, "")
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("user_id", uint(1)) })
	r.PATCH("/links/:code", h.UpdateLink)
	r.DELETE("/links/:code", h.DeleteLink)
	for _, method := range []string{"PATCH", "DELETE"} {
		for _, id := range []string{"", "0", "-1", "bad", "18446744073709551616"} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(method, "/links/shop?id="+id, bytes.NewBufferString("{}")))
			if w.Code != 400 || !bytes.Contains(w.Body.Bytes(), []byte("invalid link id")) {
				t.Fatal(method, id, w.Code, w.Body)
			}
		}
	}
}

func TestStatsRequiresOriginalLinkID(t *testing.T) {
	r := gin.New()
	r.GET("/links/:code/stats", func(c *gin.Context) { c.Set("user_id", uint(1)) }, NewURLHandler(stubURLService{}, "").Stats)
	for id, want := range map[string]int{"": 400, "0": 400, "bad": 400, "41": 404, "42": 200} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/links/shop/stats?id="+id, nil))
		if w.Code != want {
			t.Errorf("id %q got %d want %d", id, w.Code, want)
		}
	}
}
