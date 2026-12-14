package service

import (
	"context"
	"time"

	"github.com/sung2708/shorten_url/internal/model"
	"github.com/sung2708/shorten_url/internal/repository"
)

// ShortenInput describes a link to create.
type ShortenInput struct {
	URL    string
	UserID *uint
	// SelfHost is the host serving the short links, which may not itself be
	// shortened (redirect loops).
	SelfHost string
	// Alias is an optional custom short code; it needs a signed-in user.
	Alias     string
	ExpiresAt *time.Time
}

// UpdateInput lists the changes to a link; nil fields are left alone.
type UpdateInput struct {
	LinkID   uint
	URL      *string
	Alias    *string
	SelfHost string
	// SetExpiry applies ExpiresAt, which may be nil to remove the expiry.
	SetExpiry bool
	ExpiresAt *time.Time
}

// LinkPage is one page of a user's links.
type LinkPage struct {
	Links    []*model.URL
	Total    int64
	Page     int
	PageSize int
}

// LinkStats is the click history of one link.
type LinkStats struct {
	Link  *model.URL
	Days  []repository.DayCount // one entry per day, oldest first, zeros included
	Total int                   // clicks within Days
}

type UrlService interface {
	Shorten(ctx context.Context, in ShortenInput) (*model.URL, error)
	Resolve(ctx context.Context, code string) (string, error)
	ResolveWithoutClick(ctx context.Context, code string) (string, error)
	ListLinks(ctx context.Context, userID uint, search string, sort repository.LinkSort, page, pageSize int) (*LinkPage, error)
	UpdateLink(ctx context.Context, code string, userID uint, in UpdateInput) (*model.URL, error)
	DeleteLink(ctx context.Context, code string, userID, linkID uint) error
	Stats(ctx context.Context, code string, userID uint, days int) (*LinkStats, error)
}

type UserService interface {
	ValidateFirebaseSession(context.Context, string) error
	SessionVersion(ctx context.Context, userID uint) (uint, error)
	// LoginWithOAuth signs in (creating the account if needed) with a provider
	// ID token from Firebase from "Sign in with Google".
	LoginWithOAuth(ctx context.Context, accessToken string) (string, *model.User, error)
}
