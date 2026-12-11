package repository

import (
	"context"
	"errors"
	"time"

	"github.com/sung2708/shorten_url/internal/model"
	"gorm.io/gorm"
)

var (
	// ErrNotFound is returned when the requested record does not exist.
	ErrNotFound = errors.New("record not found")
	// ErrDuplicate is returned when a unique constraint is violated.
	ErrDuplicate        = errors.New("duplicate record")
	ErrCooldown         = errors.New("OTP resend cooldown")
	ErrAttemptsExceeded = errors.New("OTP attempts exceeded")
	ErrSessionChanged   = errors.New("session changed")
	ErrAlreadyVerified  = errors.New("account already verified")
)

// translate maps GORM errors onto the repository's own sentinel errors.
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return ErrNotFound
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return ErrDuplicate
	default:
		return err
	}
}

// LinkSort orders a user's links.
type LinkSort string

const (
	SortNewest LinkSort = "newest"
	SortOldest LinkSort = "oldest"
	SortClicks LinkSort = "clicks"
)

// LinkQuery selects one page of a user's links.
type LinkQuery struct {
	Search string // matched against the destination and the short code
	Sort   LinkSort
	Limit  int
	Offset int
}

// LinkUpdate lists the fields to change; nil fields are left alone.
type LinkUpdate struct {
	LongURL   *string
	ShortCode *string
	// SetExpiry applies ExpiresAt, which may be nil to remove the expiry.
	SetExpiry bool
	ExpiresAt *time.Time
}

// DayCount is the number of clicks on one UTC day.
type DayCount struct {
	Day   time.Time
	Count int
}

type UrlRepository interface {
	Save(ctx context.Context, url *model.URL) error
	// FindLongURL resolves a short code to its destination and expiry.
	FindLongURL(ctx context.Context, code string) (uint, string, *time.Time, error)
	// FindByCode reads the full record from the database.
	FindByCode(ctx context.Context, code string) (*model.URL, error)
	Update(ctx context.Context, code string, id, userID uint, upd LinkUpdate) (*model.URL, error)
	Delete(ctx context.Context, code string, id, userID uint) error
	ListByUser(ctx context.Context, userID uint, q LinkQuery) ([]*model.URL, int64, error)
	// IncrementClicks counts one click in the total and in today's bucket.
	IncrementClicks(ctx context.Context, id uint) error
	// DailyClicks returns the non-zero daily counts of a link since `since`.
	DailyClicks(ctx context.Context, urlID uint, since time.Time) ([]DayCount, error)
}

type UserRepository interface {
	Save(ctx context.Context, u *model.User) error
	Activate(ctx context.Context, id uint) error
	FindByEmail(ctx context.Context, email string) (*model.User, error)
	FindByID(ctx context.Context, id uint) (*model.User, error)
	// SetPassword stores a new password hash and marks the email as verified.
	SetPassword(ctx context.Context, id uint, hash string) error
	// MarkVerifiedByOAuth activates the account after a provider proved the email.
	// clearPassword drops a password set before the email was ever verified.
	MarkVerifiedByOAuth(ctx context.Context, id uint, clearPassword bool, imgURL string) (*model.User, error)
}
