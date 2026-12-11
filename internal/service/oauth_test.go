package service

import (
	"context"
	"errors"
	"testing"

	"github.com/sung2708/shorten_url/internal/model"
	"github.com/sung2708/shorten_url/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

type fakeVerifier struct {
	id  *OAuthIdentity
	err error
}

func (f fakeVerifier) Verify(context.Context, string) (*OAuthIdentity, error) { return f.id, f.err }

func TestLoginWithOAuth(t *testing.T) {
	ctx := context.Background()
	google := &OAuthIdentity{Email: "An@Example.com", EmailVerified: true, Name: "An Nguyen", AvatarURL: "https://img/a.png"}

	t.Run("disabled without a verifier", func(t *testing.T) {
		svc := NewUserService(newFakeUserRepo(), "secret")
		if _, _, err := svc.LoginWithOAuth(ctx, "tok"); !errors.Is(err, ErrOAuthDisabled) {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("creates a verified account", func(t *testing.T) {
		repo := newFakeUserRepo()
		svc := NewUserService(repo, "secret").WithOAuth(fakeVerifier{id: google})
		token, u, err := svc.LoginWithOAuth(ctx, "tok")
		if err != nil || token == "" {
			t.Fatalf("got %v", err)
		}
		if u.Email != "an@example.com" || !u.IsActive || u.Password != "" || u.Name != "An Nguyen" || u.ImgURL != google.AvatarURL {
			t.Fatalf("unexpected user %+v", u)
		}

	})

	t.Run("unverified sign-up loses its unproven password", func(t *testing.T) {
		hash, _ := bcrypt.GenerateFromPassword([]byte("attacker-pass"), bcrypt.MinCost)
		existing := &model.User{Name: "x", Email: "an@example.com", Password: string(hash)}
		existing.ID = 1
		repo := newFakeUserRepo(existing)
		svc := NewUserService(repo, "secret").WithOAuth(fakeVerifier{id: google})
		if _, _, err := svc.LoginWithOAuth(ctx, "tok"); err != nil {
			t.Fatal(err)
		}
		if got := repo.users[1]; !got.IsActive || got.Password != "" || got.SessionVersion != 1 {
			t.Fatalf("unexpected %+v", got)
		}
	})

	t.Run("verified account keeps its password", func(t *testing.T) {
		existing := &model.User{Name: "x", Email: "an@example.com", Password: "hash", IsActive: true}
		existing.ID = 1
		repo := newFakeUserRepo(existing)
		svc := NewUserService(repo, "secret").WithOAuth(fakeVerifier{id: google})
		if _, u, err := svc.LoginWithOAuth(ctx, "tok"); err != nil || u.ID != 1 {
			t.Fatalf("got %v %+v", err, u)
		}
		if repo.users[1].Password != "hash" {
			t.Fatal("password was cleared")
		}
	})

	t.Run("rejects unverified email", func(t *testing.T) {
		svc := NewUserService(newFakeUserRepo(), "secret").WithOAuth(fakeVerifier{id: &OAuthIdentity{Email: "a@b.c"}})
		if _, _, err := svc.LoginWithOAuth(ctx, "tok"); !errors.Is(err, ErrOAuthNoEmail) {
			t.Fatalf("got %v", err)
		}
	})
}

type duplicateOAuthRepo struct {
	*fakeUserRepo
	first bool
}

func (r *duplicateOAuthRepo) FindByEmail(ctx context.Context, email string) (*model.User, error) {
	if !r.first {
		r.first = true
		return nil, repository.ErrNotFound
	}
	return r.fakeUserRepo.FindByEmail(ctx, email)
}
func (r *duplicateOAuthRepo) Save(context.Context, *model.User) error { return repository.ErrDuplicate }
func TestOAuthDuplicateAccountClearsUnverifiedPassword(t *testing.T) {
	u := &model.User{Email: "an@example.com", Password: "attacker"}
	u.ID = 1
	repo := &duplicateOAuthRepo{fakeUserRepo: newFakeUserRepo(u)}
	svc := NewUserService(repo, "secret").WithOAuth(fakeVerifier{id: &OAuthIdentity{Email: u.Email, EmailVerified: true}})
	if _, _, err := svc.LoginWithOAuth(context.Background(), "token"); err != nil {
		t.Fatal(err)
	}
	if !u.IsActive || u.Password != "" {
		t.Fatalf("unverified account retained password: %+v", u)
	}
}
