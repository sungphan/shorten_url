package service

import (
	"context"
	"sync"
	"time"

	"github.com/sung2708/shorten_url/internal/model"
	"github.com/sung2708/shorten_url/internal/repository"
)

type fakeURLRepo struct {
	mu     sync.Mutex
	byCode map[string]*model.URL
	nextID uint
	// failSaves makes the first N saves return ErrDuplicate.
	failSaves int
	daily     []repository.DayCount
}

func newFakeURLRepo() *fakeURLRepo { return &fakeURLRepo{byCode: map[string]*model.URL{}} }

func (r *fakeURLRepo) Save(_ context.Context, u *model.URL) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failSaves > 0 {
		r.failSaves--
		return repository.ErrDuplicate
	}
	if _, ok := r.byCode[u.ShortCode]; ok {
		return repository.ErrDuplicate
	}
	r.nextID++
	u.ID = r.nextID
	r.byCode[u.ShortCode] = u
	return nil
}

func (r *fakeURLRepo) FindLongURL(ctx context.Context, code string) (uint, string, *time.Time, error) {
	u, err := r.FindByCode(ctx, code)
	if err != nil {
		return 0, "", nil, err
	}
	return u.ID, u.LongURL, u.ExpiresAt, nil
}

func (r *fakeURLRepo) Update(_ context.Context, code string, id, userID uint, upd repository.LinkUpdate) (*model.URL, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.byCode[code]
	if !ok || u.ID != id || u.UserID == nil || *u.UserID != userID {
		return nil, repository.ErrNotFound
	}
	if upd.ShortCode != nil {
		if _, taken := r.byCode[*upd.ShortCode]; taken {
			return nil, repository.ErrDuplicate
		}
		delete(r.byCode, code)
		u.ShortCode = *upd.ShortCode
		r.byCode[u.ShortCode] = u
	}
	if upd.LongURL != nil {
		u.LongURL = *upd.LongURL
	}
	if upd.SetExpiry {
		u.ExpiresAt = upd.ExpiresAt
	}
	return u, nil
}

func (r *fakeURLRepo) ListByUser(context.Context, uint, repository.LinkQuery) ([]*model.URL, int64, error) {
	return nil, 0, nil
}

func (r *fakeURLRepo) DailyClicks(_ context.Context, _ uint, _ time.Time) ([]repository.DayCount, error) {
	return r.daily, nil
}

func (r *fakeURLRepo) FindByCode(_ context.Context, code string) (*model.URL, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.byCode[code]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return u, nil
}

func (r *fakeURLRepo) Delete(_ context.Context, code string, id, userID uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if u, ok := r.byCode[code]; !ok || u.ID != id || u.UserID == nil || *u.UserID != userID {
		return repository.ErrNotFound
	}
	delete(r.byCode, code)
	return nil
}

func (r *fakeURLRepo) IncrementClicks(_ context.Context, id uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.byCode {
		if u.ID == id {
			u.ClickCount++
			return nil
		}
	}
	return repository.ErrNotFound
}

type fakeUserRepo struct {
	mu    sync.Mutex
	users map[uint]*model.User
}

func newFakeUserRepo(users ...*model.User) *fakeUserRepo {
	r := &fakeUserRepo{users: map[uint]*model.User{}}
	for _, u := range users {
		r.users[u.ID] = u
	}
	return r
}

func (r *fakeUserRepo) Save(_ context.Context, u *model.User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.users {
		if existing.Email == u.Email {
			return repository.ErrDuplicate
		}
	}
	u.ID = uint(len(r.users) + 1)
	r.users[u.ID] = u
	return nil
}

func (r *fakeUserRepo) Activate(_ context.Context, id uint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users[id].IsActive = true
	return nil
}

func (r *fakeUserRepo) FindByEmail(_ context.Context, email string) (*model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if u.Email == email {
			cp := *u
			return &cp, nil
		}
	}
	return nil, repository.ErrNotFound
}

func (r *fakeUserRepo) FindByID(_ context.Context, id uint) (*model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (r *fakeUserRepo) SetPassword(_ context.Context, id uint, hash string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.users[id].Password = hash
	r.users[id].IsActive = true
	return nil
}

func (r *fakeUserRepo) MarkVerifiedByOAuth(_ context.Context, id uint, clearPassword bool, imgURL string) (*model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u := r.users[id]
	if clearPassword && !u.IsActive {
		u.IsActive = true
		u.Password = ""
		u.SessionVersion++
	}
	if u.ImgURL == "" {
		u.ImgURL = imgURL
	}
	cp := *u
	return &cp, nil
}
