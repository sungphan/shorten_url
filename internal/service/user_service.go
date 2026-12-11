package service

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/sung2708/shorten_url/internal/model"
	"github.com/sung2708/shorten_url/internal/repository"
)

type UserServiceImpl struct {
	repo      repository.UserRepository
	jwtSecret []byte
	oauth     IdentityVerifier // nil when no provider is configured
}

func NewUserService(repo repository.UserRepository, jwtSecret string) *UserServiceImpl {
	return &UserServiceImpl{
		repo:      repo,
		jwtSecret: []byte(jwtSecret),
	}
}

// WithOAuth enables LoginWithOAuth.
func (s *UserServiceImpl) WithOAuth(v IdentityVerifier) *UserServiceImpl {
	s.oauth = v
	return s
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func (s *UserServiceImpl) LoginWithOAuth(ctx context.Context, accessToken string) (string, *model.User, error) {
	if s.oauth == nil {
		return "", nil, ErrOAuthDisabled
	}
	id, err := s.oauth.Verify(ctx, accessToken)
	if err != nil {
		return "", nil, err
	}
	email := normalizeEmail(id.Email)
	if email == "" || !id.EmailVerified {
		return "", nil, ErrOAuthNoEmail
	}

	user, err := s.repo.FindByEmail(ctx, email)
	switch {
	case errors.Is(err, repository.ErrNotFound):
		name := strings.TrimSpace(id.Name)
		if name == "" {
			name, _, _ = strings.Cut(email, "@")
		}
		user = &model.User{Name: name, Email: email, ImgURL: id.AvatarURL, IsActive: true}
		if err := s.repo.Save(ctx, user); err != nil {
			if !errors.Is(err, repository.ErrDuplicate) {
				return "", nil, err
			}
			// Created by a concurrent request: use that account.
			if user, err = s.repo.FindByEmail(ctx, email); err != nil {
				return "", nil, err
			}
		}
	case err != nil:
		return "", nil, err
	}
	if !user.IsActive {
		// Someone signed up with this address but never proved it. The provider
		// just did, so the account is the provider user's: drop the unproven
		// password, or whoever set it could still sign in.
		user, err = s.repo.MarkVerifiedByOAuth(ctx, user.ID, true, id.AvatarURL)
		if err != nil {
			return "", nil, err
		}
	} else {
		if user.ImgURL == "" && id.AvatarURL != "" {
			if _, err := s.repo.MarkVerifiedByOAuth(ctx, user.ID, false, id.AvatarURL); err != nil {
				log.Printf("could not save avatar for user %d: %v", user.ID, err)
			}
			user.ImgURL = id.AvatarURL
		}
	}

	token, err := s.generateFirebaseJWT(user, accessToken, id.ExpiresAt)
	if err != nil {
		return "", nil, err
	}
	return token, user, nil
}

func (s *UserServiceImpl) ValidateFirebaseSession(ctx context.Context, token string) error {
	if s.oauth == nil || token == "" {
		return ErrInvalidOAuthToken
	}
	_, err := s.oauth.Verify(ctx, token)
	return err
}

func (s *UserServiceImpl) generateFirebaseJWT(user *model.User, firebaseToken string, expiry int64) (string, error) {
	if expiry <= 0 {
		expiry = time.Now().Add(time.Hour).Unix()
	}
	claims := jwt.MapClaims{"user_id": user.ID, "is_verified": user.IsActive, "session_version": user.SessionVersion,
		"firebase_token": firebaseToken, "exp": expiry, "iat": time.Now().Unix()}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.jwtSecret)
}

func (s *UserServiceImpl) SessionVersion(ctx context.Context, userID uint) (uint, error) {
	user, err := s.repo.FindByID(ctx, userID)
	if err != nil {
		return 0, err
	}
	return user.SessionVersion, nil
}
