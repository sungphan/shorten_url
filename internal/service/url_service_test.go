package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sung2708/shorten_url/internal/model"
	"github.com/sung2708/shorten_url/internal/repository"
)

func TestNormalizeURL(t *testing.T) {
	s := NewUrlService(newFakeURLRepo(), []string{"tinyr.site", "tinyr-lvnj.onrender.com"})
	cases := []struct {
		in      string
		want    string
		wantErr error
	}{
		{"example.com/a?b=1", "https://example.com/a?b=1", nil},
		{"  HTTP://Example.com ", "http://Example.com", nil},
		{"javascript:alert(1)", "", ErrInvalidURL},
		{"ftp://example.com", "", ErrInvalidURL},
		{"https://google.com@evil.com", "", ErrInvalidURL},
		{"", "", ErrInvalidURL},
		{"http://localhost:8080", "", ErrBlockedURL},
		{"http://127.0.0.1/admin", "", ErrBlockedURL},
		{"http://10.0.0.5", "", ErrBlockedURL},
		{"http://169.254.169.254/latest/meta-data", "", ErrBlockedURL},
		{"http://[::1]/", "", ErrBlockedURL},
		{"https://tinyr.site/abc", "", ErrBlockedURL},
		{"https://tinyr-lvnj.onrender.com/abc", "", ErrBlockedURL},
		{"https://tinyr.site./abc", "", ErrBlockedURL},
		{"https://api.example.org./abc", "", ErrBlockedURL},
		{"http://localhost./abc", "", ErrBlockedURL},
		{"https://ui.tinyr.site/abc", "", ErrBlockedURL},
		{"https://api.example.org/x", "", ErrBlockedURL}, // selfHost below
	}
	for _, c := range cases {
		got, err := s.normalizeURL(c.in, "api.example.org:443")
		if !errors.Is(err, c.wantErr) || got != c.want {
			t.Errorf("normalizeURL(%q) = %q, %v; want %q, %v", c.in, got, err, c.want, c.wantErr)
		}
	}
}

func TestGenerateCode(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		c, err := generateCode()
		if err != nil {
			t.Fatal(err)
		}
		if len(c) != codeLength || !IsValidCode(c) {
			t.Fatalf("bad code %q", c)
		}
		if seen[c] {
			t.Fatalf("duplicate code %q", c)
		}
		seen[c] = true
	}
}

func TestShortenSameURLTwice(t *testing.T) {
	s := NewUrlService(newFakeURLRepo(), nil)
	a, err := s.Shorten(context.Background(), ShortenInput{URL: "example.com", UserID: nil})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Shorten(context.Background(), ShortenInput{URL: "example.com", UserID: nil})
	if err != nil {
		t.Fatalf("second shorten of the same URL failed: %v", err)
	}
	if a.ShortCode == b.ShortCode {
		t.Fatal("expected distinct codes")
	}
}

func TestShortenRetriesOnCollision(t *testing.T) {
	repo := newFakeURLRepo()
	repo.failSaves = maxCodeRetries - 1
	s := NewUrlService(repo, nil)
	if _, err := s.Shorten(context.Background(), ShortenInput{URL: "example.com", UserID: nil}); err != nil {
		t.Fatalf("expected success after retries, got %v", err)
	}

	repo.failSaves = maxCodeRetries
	if _, err := s.Shorten(context.Background(), ShortenInput{URL: "example.com", UserID: nil}); err == nil {
		t.Fatal("expected failure when every attempt collides")
	}
}

func TestDeleteLinkOwnership(t *testing.T) {
	ctx := context.Background()
	s := NewUrlService(newFakeURLRepo(), nil)
	owner, other := uint(1), uint(2)

	link, err := s.Shorten(ctx, ShortenInput{URL: "example.com", UserID: &owner})
	if err != nil {
		t.Fatal(err)
	}
	anon, err := s.Shorten(ctx, ShortenInput{URL: "example.com", UserID: nil})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteLink(ctx, link.ShortCode, other, link.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("other user: got %v, want ErrForbidden", err)
	}
	if err := s.DeleteLink(ctx, anon.ShortCode, owner, anon.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("anonymous link: got %v, want ErrForbidden", err)
	}
	if err := s.DeleteLink(ctx, "zzzzzzz", owner, link.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: got %v, want ErrNotFound", err)
	}
	if err := s.DeleteLink(ctx, link.ShortCode, owner, link.ID); err != nil {
		t.Fatalf("owner delete: %v", err)
	}
	if _, err := s.Resolve(ctx, link.ShortCode); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted link still resolves: %v", err)
	}
}

func TestResolveRejectsBadCodes(t *testing.T) {
	s := NewUrlService(newFakeURLRepo(), nil)
	for _, code := range []string{"", "favicon.ico", "a/b", "../x", "aaaaaaaaaaaaaaaaaaaa"} {
		if _, err := s.Resolve(context.Background(), code); !errors.Is(err, ErrNotFound) {
			t.Errorf("Resolve(%q) = %v, want ErrNotFound", code, err)
		}
	}
}

func TestResolveWithoutClick(t *testing.T) {
	ctx := context.Background()
	repo := newFakeURLRepo()
	link := &model.URL{ShortCode: "abc", LongURL: "https://example.com"}
	if err := repo.Save(ctx, link); err != nil {
		t.Fatal(err)
	}
	svc := NewUrlService(repo, nil)
	if got, err := svc.ResolveWithoutClick(ctx, "abc"); err != nil || got != link.LongURL || link.ClickCount != 0 {
		t.Fatalf("HEAD lookup: %q %v clicks=%d", got, err, link.ClickCount)
	}
	if _, err := svc.Resolve(ctx, "abc"); err != nil || link.ClickCount != 1 {
		t.Fatalf("GET lookup: %v clicks=%d", err, link.ClickCount)
	}
	if _, err := svc.ResolveWithoutClick(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	expired := time.Now().Add(-time.Minute)
	link.ExpiresAt = &expired
	if _, err := svc.ResolveWithoutClick(ctx, "abc"); !errors.Is(err, ErrLinkExpired) || link.ClickCount != 1 {
		t.Fatalf("expired: %v clicks=%d", err, link.ClickCount)
	}
}

type failedClickRepo struct {
	*fakeURLRepo
	err    error
	cancel context.CancelFunc
}

func (r failedClickRepo) IncrementClicks(context.Context, uint) error {
	if r.cancel != nil {
		r.cancel()
	}
	return r.err
}

func TestResolveClickFailure(t *testing.T) {
	const dest = "https://example.com"
	for _, tc := range []struct {
		name        string
		writeErr    error
		cancelWrite bool
		wantURL     string
		wantErr     error
	}{
		{"database unavailable", errors.New("database unavailable"), false, dest, nil},
		{"deleted", repository.ErrNotFound, false, "", ErrNotFound},
		{"cancelled", errors.New("write interrupted"), true, "", context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			repo := failedClickRepo{fakeURLRepo: newFakeURLRepo(), err: tc.writeErr}
			if err := repo.Save(ctx, &model.URL{ShortCode: "abc", LongURL: dest}); err != nil {
				t.Fatal(err)
			}
			if tc.cancelWrite {
				repo.cancel = cancel
			}
			got, err := NewUrlService(repo, nil).Resolve(ctx, "abc")
			if got != tc.wantURL || !errors.Is(err, tc.wantErr) {
				t.Fatalf("got %q, %v; want %q, %v", got, err, tc.wantURL, tc.wantErr)
			}
		})
	}
}

type pageCaptureRepo struct {
	*fakeURLRepo
	query repository.LinkQuery
}

func (r *pageCaptureRepo) ListByUser(_ context.Context, _ uint, q repository.LinkQuery) ([]*model.URL, int64, error) {
	r.query = q
	return nil, 0, nil
}

func TestListLinksPageOverflow(t *testing.T) {
	repo := &pageCaptureRepo{fakeURLRepo: newFakeURLRepo()}
	svc := NewUrlService(repo, nil)
	limit := int(^uint(0)>>1)/100 + 1
	if _, err := svc.ListLinks(context.Background(), 1, "", repository.SortNewest, limit, 100); err != nil || repo.query.Offset != (limit-1)*100 {
		t.Fatalf("valid page: offset %d, error %v", repo.query.Offset, err)
	}
	if _, err := svc.ListLinks(context.Background(), 1, "", repository.SortNewest, limit+1, 100); !errors.Is(err, ErrInvalidPage) {
		t.Fatalf("overflow page: %v", err)
	}
}

type blockedClickRepo struct{ *fakeURLRepo }

func (r blockedClickRepo) IncrementClicks(ctx context.Context, _ uint) error {
	<-ctx.Done()
	return ctx.Err()
}
func TestSlowClickStillRedirects(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	repo := blockedClickRepo{newFakeURLRepo()}
	if err := repo.Save(ctx, &model.URL{ShortCode: "shop", LongURL: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
	if dest, err := NewUrlService(repo, nil).Resolve(ctx, "shop"); err != nil || dest != "https://example.com" {
		t.Fatal(dest, err)
	}
}
