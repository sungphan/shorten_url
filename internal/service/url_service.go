package service

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"math/big"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/sung2708/shorten_url/internal/model"
	"github.com/sung2708/shorten_url/internal/repository"
)

const (
	codeAlphabet   = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	codeLength     = 7 // 62^7 ≈ 3.5 trillion codes
	maxCodeRetries = 5
	maxURLLength   = 2048
	minAliasLength = 3
	maxAliasLength = 32
	maxExpiry      = 10 * 365 * 24 * time.Hour
	maxStatsDays   = 365
	maxPageSize    = 100
)

// reservedAliases are paths the app itself uses, or might, on the short-link
// domain. Compared in lower case.
var reservedAliases = map[string]struct{}{
	"api": {}, "auth": {}, "verify": {}, "links": {}, "assets": {}, "static": {},
	"login": {}, "logout": {}, "signin": {}, "signup": {}, "register": {},
	"forgot-password": {}, "reset-password": {}, "account": {}, "settings": {},
	"admin": {}, "health": {}, "about": {}, "help": {}, "terms": {}, "privacy": {},
}

type UrlServiceImpl struct {
	repo         repository.UrlRepository
	blockedHosts map[string]struct{}
}

func NewUrlService(repo repository.UrlRepository, blockedHosts []string) *UrlServiceImpl {
	blocked := make(map[string]struct{}, len(blockedHosts))
	for _, h := range blockedHosts {
		blocked[strings.TrimRight(strings.ToLower(strings.TrimSpace(h)), ".")] = struct{}{}
	}
	return &UrlServiceImpl{repo: repo, blockedHosts: blocked}
}

// generateCode returns a random base62 code using a CSPRNG.
func generateCode() (string, error) {
	b := make([]byte, codeLength)
	max := big.NewInt(int64(len(codeAlphabet)))
	for i := range b {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b[i] = codeAlphabet[n.Int64()]
	}
	return string(b), nil
}

func isCodeChar(c rune) bool {
	return strings.ContainsRune(codeAlphabet, c) || c == '-' || c == '_'
}

// IsValidCode reports whether s could be a short code: a generated base62 code
// (old ones are 6 hex chars) or a custom alias.
func IsValidCode(s string) bool {
	if len(s) == 0 || len(s) > maxAliasLength {
		return false
	}
	for _, c := range s {
		if !isCodeChar(c) {
			return false
		}
	}
	return true
}

// validateAlias checks a user-chosen short code.
func validateAlias(alias string) error {
	if len(alias) < minAliasLength || !IsValidCode(alias) {
		return ErrInvalidAlias
	}
	if _, ok := reservedAliases[strings.ToLower(alias)]; ok {
		return ErrReservedAlias
	}
	return nil
}

// validateExpiry rejects expiries in the past or absurdly far away.
func validateExpiry(t *time.Time, now time.Time) error {
	if t == nil {
		return nil
	}
	if !t.After(now) || t.Sub(now) > maxExpiry {
		return ErrInvalidExpiry
	}
	return nil
}

// normalizeURL validates a user-supplied URL and returns its canonical form.
func (u *UrlServiceImpl) normalizeURL(raw, selfHost string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxURLLength {
		return "", ErrInvalidURL
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", ErrInvalidURL
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", ErrInvalidURL
	}
	host := strings.TrimRight(strings.ToLower(parsed.Hostname()), ".")
	if host == "" || parsed.User != nil {
		// Userinfo ("https://google.com@evil.com") is a classic phishing trick.
		return "", ErrInvalidURL
	}
	if isPrivateHost(host) {
		return "", ErrBlockedURL
	}
	if u.isBlocked(host) || (selfHost != "" && host == strings.TrimRight(strings.ToLower(stripPort(selfHost)), ".")) {
		return "", ErrBlockedURL
	}
	parsed.Scheme = scheme
	return parsed.String(), nil
}

func (u *UrlServiceImpl) isBlocked(host string) bool {
	for h := host; h != ""; {
		if _, ok := u.blockedHosts[h]; ok {
			return true
		}
		i := strings.IndexByte(h, '.')
		if i < 0 {
			break
		}
		h = h[i+1:] // also block subdomains of blocked hosts
	}
	return false
}

func stripPort(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return hostport
}

// isPrivateHost rejects localhost and literal IPs in internal ranges.
// Hostnames are not resolved here, so a public name pointing at a private IP still passes.
func isPrivateHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

func (u *UrlServiceImpl) Shorten(ctx context.Context, in ShortenInput) (*model.URL, error) {
	normalized, err := u.normalizeURL(in.URL, in.SelfHost)
	if err != nil {
		return nil, err
	}
	if err := validateExpiry(in.ExpiresAt, time.Now()); err != nil {
		return nil, err
	}

	if alias := strings.TrimSpace(in.Alias); alias != "" {
		if in.UserID == nil {
			return nil, ErrAliasNeedsLogin
		}
		if err := validateAlias(alias); err != nil {
			return nil, err
		}
		link := &model.URL{LongURL: normalized, ShortCode: alias, UserID: in.UserID, ExpiresAt: in.ExpiresAt}
		if err := u.repo.Save(ctx, link); err != nil {
			if errors.Is(err, repository.ErrDuplicate) {
				return nil, ErrAliasTaken
			}
			return nil, err
		}
		return link, nil
	}

	for attempt := 0; attempt < maxCodeRetries; attempt++ {
		code, err := generateCode()
		if err != nil {
			return nil, err
		}
		link := &model.URL{LongURL: normalized, ShortCode: code, UserID: in.UserID, ExpiresAt: in.ExpiresAt}
		err = u.repo.Save(ctx, link)
		if err == nil {
			return link, nil
		}
		if !errors.Is(err, repository.ErrDuplicate) {
			return nil, err
		}
	}
	return nil, errors.New("could not allocate a unique short code")
}

func (u *UrlServiceImpl) Resolve(ctx context.Context, code string) (string, error) {
	return u.resolve(ctx, code, true)
}

func (u *UrlServiceImpl) ResolveWithoutClick(ctx context.Context, code string) (string, error) {
	return u.resolve(ctx, code, false)
}

func (u *UrlServiceImpl) resolve(ctx context.Context, code string, countClick bool) (string, error) {
	if !IsValidCode(code) {
		return "", ErrNotFound
	}
	id, longURL, expiresAt, err := u.repo.FindLongURL(ctx, code)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return "", ErrNotFound
		}
		return "", err
	}
	if expiresAt != nil && !time.Now().Before(*expiresAt) {
		return "", ErrLinkExpired
	}

	// Count within the request so shutdown waits for the write.
	if countClick {
		clickCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		if err := u.repo.IncrementClicks(clickCtx, id); err != nil {
			if errors.Is(err, repository.ErrNotFound) {
				return "", ErrNotFound
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			log.Printf("could not record click for link %d: %v", id, err)
		}
	}
	return longURL, nil
}

func (u *UrlServiceImpl) ListLinks(ctx context.Context, userID uint, search string, sort repository.LinkSort, page, pageSize int) (*LinkPage, error) {
	if pageSize <= 0 {
		pageSize = 20
	}
	pageSize = min(pageSize, maxPageSize)
	if page <= 0 {
		page = 1
	}
	if page-1 > int(^uint(0)>>1)/pageSize {
		return nil, ErrInvalidPage
	}
	switch sort {
	case repository.SortNewest, repository.SortOldest, repository.SortClicks:
	default:
		sort = repository.SortNewest
	}
	links, total, err := u.repo.ListByUser(ctx, userID, repository.LinkQuery{
		Search: search, Sort: sort, Limit: pageSize, Offset: (page - 1) * pageSize,
	})
	if err != nil {
		return nil, err
	}
	return &LinkPage{Links: links, Total: total, Page: page, PageSize: pageSize}, nil
}

// ownedLink loads a link from the DB and checks it
// belongs to userID.
func (u *UrlServiceImpl) ownedLink(ctx context.Context, code string, userID uint) (*model.URL, error) {
	if !IsValidCode(code) {
		return nil, ErrNotFound
	}
	link, err := u.repo.FindByCode(ctx, code)
	return checkOwner(link, userID, err)
}

func checkOwner(link *model.URL, userID uint, err error) (*model.URL, error) {
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if link.UserID == nil || *link.UserID != userID {
		return nil, ErrForbidden
	}
	return link, nil
}

func (u *UrlServiceImpl) UpdateLink(ctx context.Context, code string, userID uint, in UpdateInput) (*model.URL, error) {
	owned, err := u.ownedLink(ctx, code, userID)
	if err != nil {
		return nil, err
	}

	if owned.ID != in.LinkID {
		return nil, ErrNotFound
	}
	var upd repository.LinkUpdate
	if in.URL != nil {
		normalized, err := u.normalizeURL(*in.URL, in.SelfHost)
		if err != nil {
			return nil, err
		}
		upd.LongURL = &normalized
	}
	if in.Alias != nil {
		alias := strings.TrimSpace(*in.Alias)
		if alias != code {
			if err := validateAlias(alias); err != nil {
				return nil, err
			}
			upd.ShortCode = &alias
		}
	}
	if in.SetExpiry {
		if err := validateExpiry(in.ExpiresAt, time.Now()); err != nil {
			return nil, err
		}
		upd.SetExpiry, upd.ExpiresAt = true, in.ExpiresAt
	}

	link, err := u.repo.Update(ctx, code, owned.ID, userID, upd)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrDuplicate):
			return nil, ErrAliasTaken
		case errors.Is(err, repository.ErrNotFound):
			return nil, ErrNotFound
		}
		return nil, err
	}
	return link, nil
}

func (u *UrlServiceImpl) DeleteLink(ctx context.Context, code string, userID, linkID uint) error {
	owned, err := u.ownedLink(ctx, code, userID)
	if err != nil {
		return err
	}
	if owned.ID != linkID {
		return ErrNotFound
	}
	if err := u.repo.Delete(ctx, code, owned.ID, userID); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func (u *UrlServiceImpl) Stats(ctx context.Context, code string, userID uint, days int) (*LinkStats, error) {
	if !IsValidCode(code) {
		return nil, ErrNotFound
	}
	days = max(1, min(days, maxStatsDays))

	today := time.Now().UTC().Truncate(24 * time.Hour)
	since := today.AddDate(0, 0, -(days - 1))
	link, counts, err := u.repo.LinkStats(ctx, code, userID, since)
	if _, err := checkOwner(link, userID, err); err != nil {
		return nil, err
	}
	byDay := make(map[string]int, len(counts))
	for _, c := range counts {
		byDay[c.Day.UTC().Format(time.DateOnly)] = c.Count
	}

	stats := &LinkStats{Link: link, Days: make([]repository.DayCount, days)}
	for i := range days {
		d := since.AddDate(0, 0, i)
		n := byDay[d.Format(time.DateOnly)]
		stats.Days[i] = repository.DayCount{Day: d, Count: n}
		stats.Total += n
	}
	return stats, nil
}
