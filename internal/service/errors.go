package service

import "errors"

// Sentinel errors returned by services. Handlers map them to HTTP status codes
// with errors.Is; anything else is treated as an internal error.
var (
	ErrOAuthDisabled               = errors.New("sign-in with this provider is not enabled")
	ErrInvalidOAuthToken           = errors.New("sign-in with the provider failed, try again")
	ErrOAuthEmailNeedsVerification = errors.New("google email requires separate verification")
	ErrOAuthNoEmail                = errors.New("your provider account has no verified email")
	ErrNotFound                    = errors.New("not found")
	ErrForbidden                   = errors.New("you do not own this link")
	ErrInvalidURL                  = errors.New("invalid url")
	ErrBlockedURL                  = errors.New("this destination is not allowed")
	ErrInvalidAlias                = errors.New("alias must be 3-32 letters, digits, - or _")
	ErrReservedAlias               = errors.New("this alias is reserved")
	ErrAliasTaken                  = errors.New("this alias is already taken")
	ErrAliasNeedsLogin             = errors.New("sign in to choose a custom alias")
	ErrInvalidExpiry               = errors.New("expiry must be in the future and within 10 years")
	ErrInvalidPage                 = errors.New("page is too large")
	ErrLinkExpired                 = errors.New("this link has expired")
)
