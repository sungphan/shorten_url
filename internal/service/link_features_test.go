package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/sung2708/shorten_url/internal/model"
	"github.com/sung2708/shorten_url/internal/repository"
)

func TestShortenWithAlias(t *testing.T) {
	ctx := context.Background()
	s := NewUrlService(newFakeURLRepo(), nil)
	user := uint(1)

	link, err := s.Shorten(ctx, ShortenInput{URL: "example.com", UserID: &user, Alias: "summer-sale"})
	if err != nil || link.ShortCode != "summer-sale" {
		t.Fatalf("got %v, %v", link, err)
	}

	cases := []struct {
		name string
		in   ShortenInput
		want error
	}{
		{"taken", ShortenInput{URL: "example.com", UserID: &user, Alias: "summer-sale"}, ErrAliasTaken},
		{"guest", ShortenInput{URL: "example.com", Alias: "mine"}, ErrAliasNeedsLogin},
		{"too short", ShortenInput{URL: "example.com", UserID: &user, Alias: "ab"}, ErrInvalidAlias},
		{"bad chars", ShortenInput{URL: "example.com", UserID: &user, Alias: "a/b c"}, ErrInvalidAlias},
		{"reserved", ShortenInput{URL: "example.com", UserID: &user, Alias: "API"}, ErrReservedAlias},
	}
	for _, c := range cases {
		if _, err := s.Shorten(ctx, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
}

func TestShortenRejectsBadExpiry(t *testing.T) {
	s := NewUrlService(newFakeURLRepo(), nil)
	past := time.Now().Add(-time.Minute)
	far := time.Now().AddDate(11, 0, 0)
	for _, exp := range []*time.Time{&past, &far} {
		if _, err := s.Shorten(context.Background(), ShortenInput{URL: "example.com", ExpiresAt: exp}); !errors.Is(err, ErrInvalidExpiry) {
			t.Errorf("expiry %v: got %v", exp, err)
		}
	}
}

func TestResolveExpiredLink(t *testing.T) {
	repo := newFakeURLRepo()
	s := NewUrlService(repo, nil)
	soon := time.Now().Add(time.Hour)
	link, err := s.Shorten(context.Background(), ShortenInput{URL: "example.com", ExpiresAt: &soon})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Resolve(context.Background(), link.ShortCode); err != nil {
		t.Fatalf("live link: %v", err)
	}
	past := time.Now().Add(-time.Second)
	repo.byCode[link.ShortCode].ExpiresAt = &past
	if _, err := s.Resolve(context.Background(), link.ShortCode); !errors.Is(err, ErrLinkExpired) {
		t.Fatalf("expired link: got %v", err)
	}
}

func TestUpdateLink(t *testing.T) {
	ctx := context.Background()
	s := NewUrlService(newFakeURLRepo(), nil)
	owner, other := uint(1), uint(2)
	link, _ := s.Shorten(ctx, ShortenInput{URL: "example.com", UserID: &owner})
	taken, _ := s.Shorten(ctx, ShortenInput{URL: "example.org", UserID: &owner, Alias: "taken"})

	alias, dest := "new-name", "https://example.net/page"
	if _, err := s.UpdateLink(ctx, link.ShortCode, other, UpdateInput{LinkID: link.ID, Alias: &alias}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("other user: got %v", err)
	}
	if _, err := s.UpdateLink(ctx, link.ShortCode, owner, UpdateInput{LinkID: link.ID, Alias: &taken.ShortCode}); !errors.Is(err, ErrAliasTaken) {
		t.Fatalf("taken alias: got %v", err)
	}

	exp := time.Now().Add(24 * time.Hour)
	got, err := s.UpdateLink(ctx, link.ShortCode, owner, UpdateInput{LinkID: link.ID, Alias: &alias, URL: &dest, SetExpiry: true, ExpiresAt: &exp})
	if err != nil || got.ShortCode != alias || got.LongURL != dest || got.ExpiresAt == nil {
		t.Fatalf("got %+v, %v", got, err)
	}
	got, err = s.UpdateLink(ctx, alias, owner, UpdateInput{LinkID: link.ID, SetExpiry: true})
	if err != nil || got.ExpiresAt != nil {
		t.Fatalf("clearing expiry: got %+v, %v", got, err)
	}
}

func TestStatsFillsEveryDay(t *testing.T) {
	ctx := context.Background()
	repo := newFakeURLRepo()
	s := NewUrlService(repo, nil)
	owner := uint(1)
	link, _ := s.Shorten(ctx, ShortenInput{URL: "example.com", UserID: &owner})
	today := time.Now().UTC().Truncate(24 * time.Hour)
	repo.daily = []repository.DayCount{{Day: today.AddDate(0, 0, -2), Count: 4}, {Day: today, Count: 1}}

	stats, err := s.Stats(ctx, link.ShortCode, owner, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Days) != 7 || stats.Total != 5 || stats.Days[4].Count != 4 || stats.Days[6].Count != 1 || stats.Days[5].Count != 0 {
		t.Fatalf("got %+v", stats)
	}
	if _, err := s.Stats(ctx, link.ShortCode, 99, 7); !errors.Is(err, ErrForbidden) {
		t.Fatalf("other user: got %v", err)
	}
}

type replacedLinkRepo struct {
	*fakeURLRepo
	victim *model.URL
}

func (r *replacedLinkRepo) Update(ctx context.Context, code string, id, userID uint, upd repository.LinkUpdate) (*model.URL, error) {
	r.mu.Lock()
	r.byCode[code] = r.victim
	r.mu.Unlock()
	return r.fakeURLRepo.Update(ctx, code, id, userID, upd)
}
func (r *replacedLinkRepo) Delete(ctx context.Context, code string, id, userID uint) error {
	r.mu.Lock()
	r.byCode[code] = r.victim
	r.mu.Unlock()
	return r.fakeURLRepo.Delete(ctx, code, id, userID)
}
func TestReassignedCodeCannotBeUpdatedOrDeleted(t *testing.T) {
	for _, operation := range []string{"update", "delete"} {
		t.Run(operation, func(t *testing.T) {
			owner, other := uint(1), uint(2)
			original := &model.URL{ShortCode: "abc", LongURL: "https://one.example", UserID: &owner}
			original.ID = 1
			victim := &model.URL{ShortCode: "abc", LongURL: "https://two.example", UserID: &other}
			victim.ID = 2
			base := newFakeURLRepo()
			base.byCode["abc"] = original
			svc := NewUrlService(&replacedLinkRepo{fakeURLRepo: base, victim: victim}, nil)
			var err error
			if operation == "update" {
				dest := "https://attacker.example"
				_, err = svc.UpdateLink(context.Background(), "abc", owner, UpdateInput{LinkID: original.ID, URL: &dest})
			} else {
				err = svc.DeleteLink(context.Background(), "abc", owner, original.ID)
			}
			if !errors.Is(err, ErrNotFound) || base.byCode["abc"] != victim || victim.LongURL != "https://two.example" {
				t.Fatalf("victim changed: %v %+v", err, victim)
			}
		})
	}
}

type delayedClicksRepo struct {
	*fakeURLRepo
	started chan struct{}
	resume  chan struct{}
	done    chan struct{}
}

func (r *delayedClicksRepo) IncrementClicks(ctx context.Context, id uint) error {
	close(r.started)
	<-r.resume
	defer close(r.done)
	return r.fakeURLRepo.IncrementClicks(ctx, id)
}

func TestResolveDeletedBeforeClickReturnsNotFound(t *testing.T) {
	ctx := context.Background()
	base := newFakeURLRepo()
	owner := uint(1)
	link := &model.URL{ShortCode: "abc", LongURL: "https://example.com", UserID: &owner}
	if err := base.Save(ctx, link); err != nil {
		t.Fatal(err)
	}
	repo := &delayedClicksRepo{fakeURLRepo: base, started: make(chan struct{}), resume: make(chan struct{}), done: make(chan struct{})}
	svc := NewUrlService(repo, nil)
	result := make(chan error, 1)
	go func() { _, err := svc.Resolve(ctx, "abc"); result <- err }()
	<-repo.started
	if err := base.Delete(ctx, "abc", link.ID, owner); err != nil {
		t.Fatal(err)
	}
	close(repo.resume)
	if err := <-result; !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}
func TestClickFollowsOriginalLinkAfterAliasReuse(t *testing.T) {
	ctx := context.Background()
	base := newFakeURLRepo()
	owner := uint(1)
	original := &model.URL{ShortCode: "abc", LongURL: "https://one.example", UserID: &owner}
	if err := base.Save(ctx, original); err != nil {
		t.Fatal(err)
	}
	repo := &delayedClicksRepo{fakeURLRepo: base, started: make(chan struct{}), resume: make(chan struct{}), done: make(chan struct{})}
	svc := NewUrlService(repo, nil)
	result := make(chan error, 1)
	go func() { _, err := svc.Resolve(ctx, "abc"); result <- err }()
	<-repo.started
	alias := "new-code"
	if _, err := base.Update(ctx, "abc", original.ID, owner, repository.LinkUpdate{ShortCode: &alias}); err != nil {
		t.Fatal(err)
	}
	replacement := &model.URL{ShortCode: "abc", LongURL: "https://two.example", UserID: &owner}
	if err := base.Save(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	close(repo.resume)
	<-repo.done
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if original.ClickCount != 1 || replacement.ClickCount != 0 {
		t.Fatalf("original=%d replacement=%d", original.ClickCount, replacement.ClickCount)
	}
}

func TestStaleTabCannotMutateReplacement(t *testing.T) {
	ctx := context.Background()
	owner := uint(1)
	svc := NewUrlService(newFakeURLRepo(), nil)
	input := ShortenInput{URL: "example.com", Alias: "shop", UserID: &owner}
	old, err := svc.Shorten(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	alias := "shop-old"
	if _, err := svc.UpdateLink(ctx, "shop", owner, UpdateInput{LinkID: old.ID, Alias: &alias}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Shorten(ctx, input); err != nil {
		t.Fatal(err)
	}
	dest := "example.org"
	if _, err := svc.UpdateLink(ctx, "shop", owner, UpdateInput{LinkID: old.ID, URL: &dest}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := svc.DeleteLink(ctx, "shop", owner, old.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}
