package repository

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/sung2708/shorten_url/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type URLRepositoryImpl struct{ db *gorm.DB }

func NewURLRepository(db *gorm.DB) *URLRepositoryImpl {
	return &URLRepositoryImpl{db: db}
}

func (r *URLRepositoryImpl) Save(ctx context.Context, url *model.URL) error {
	if err := r.db.WithContext(ctx).Create(url).Error; err != nil {
		return translate(err)
	}
	return nil
}

func (r *URLRepositoryImpl) FindLongURL(ctx context.Context, code string) (uint, string, *time.Time, error) {
	url, err := r.FindByCode(ctx, code)
	if err != nil {
		return 0, "", nil, err
	}
	return url.ID, url.LongURL, url.ExpiresAt, nil
}

func (r *URLRepositoryImpl) FindByCode(ctx context.Context, code string) (*model.URL, error) {
	var url model.URL
	if err := r.db.WithContext(ctx).Where("short_code = ?", code).First(&url).Error; err != nil {
		return nil, translate(err)
	}
	return &url, nil
}

func (r *URLRepositoryImpl) Update(ctx context.Context, code string, id, userID uint, upd LinkUpdate) (*model.URL, error) {
	updates := map[string]any{}
	if upd.LongURL != nil {
		updates["long_url"] = *upd.LongURL
	}
	if upd.ShortCode != nil {
		updates["short_code"] = *upd.ShortCode
	}
	if upd.SetExpiry {
		updates["expires_at"] = upd.ExpiresAt
	}
	if len(updates) == 0 {
		var link model.URL
		if err := r.db.WithContext(ctx).Where("id = ? AND user_id = ? AND short_code = ?", id, userID, code).First(&link).Error; err != nil {
			return nil, translate(err)
		}
		return &link, nil
	}

	var url model.URL
	res := r.db.WithContext(ctx).Model(&url).
		Clauses(clause.Returning{}).
		Where("id = ? AND user_id = ? AND short_code = ?", id, userID, code).
		Updates(updates)
	if res.Error != nil {
		return nil, translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}

	return &url, nil
}

func (r *URLRepositoryImpl) Delete(ctx context.Context, code string, id, userID uint) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var url model.URL
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND user_id = ? AND short_code = ?", id, userID, code).First(&url).Error; err != nil {
			return translate(err)
		}
		if err := tx.Where("url_id = ?", url.ID).Delete(&model.LinkClickDaily{}).Error; err != nil {
			return err
		}
		// Hard delete: a soft-deleted row would keep holding the unique short code.
		return tx.Unscoped().Delete(&url).Error
	})
}

// escapeLike makes s match literally inside a LIKE pattern.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// The two reads must see the same rows even during concurrent writes.
func (r *URLRepositoryImpl) snapshot(ctx context.Context, read func(*gorm.DB) error) error {
	return r.db.WithContext(ctx).Transaction(read, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
}

func (r *URLRepositoryImpl) ListByUser(ctx context.Context, userID uint, q LinkQuery) (links []*model.URL, total int64, err error) {
	err = r.snapshot(ctx, func(tx *gorm.DB) error {
		query := tx.Model(&model.URL{}).Where("user_id = ?", userID)
		if s := strings.TrimSpace(q.Search); s != "" {
			like := "%" + escapeLike(s) + "%"
			query = query.Where("(long_url ILIKE ? OR short_code ILIKE ?)", like, like)
		}

		if err := query.Count(&total).Error; err != nil {
			return err
		}

		switch q.Sort {
		case SortOldest:
			query = query.Order("id asc")
		case SortClicks:
			query = query.Order("click_count desc").Order("id desc")
		default:
			query = query.Order("id desc")
		}

		return query.Limit(q.Limit).Offset(q.Offset).Find(&links).Error
	})
	return
}

func (r *URLRepositoryImpl) IncrementClicks(ctx context.Context, id uint) error {
	day := time.Now().UTC().Format(time.DateOnly)
	// One atomic statement keeps both counters in sync without extra round trips.
	res := r.db.WithContext(ctx).Exec(`WITH clicked AS (
 UPDATE urls SET click_count = click_count + 1
 WHERE id = ? AND deleted_at IS NULL RETURNING id
 )
 INSERT INTO link_clicks_daily (url_id, day, count)
 SELECT id, ?::date, 1 FROM clicked
 ON CONFLICT (url_id, day) DO UPDATE SET count = link_clicks_daily.count + 1`, id, day)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *URLRepositoryImpl) LinkStats(ctx context.Context, code string, userID uint, since time.Time) (link *model.URL, counts []DayCount, err error) {
	err = r.snapshot(ctx, func(tx *gorm.DB) error {
		var lookupErr error
		link, lookupErr = NewURLRepository(tx).FindByCode(ctx, code)
		if lookupErr != nil || link.UserID == nil || *link.UserID != userID {
			return lookupErr
		}
		return tx.Model(&model.LinkClickDaily{}).Select("day, count").
			Where("url_id = ? AND day >= ?::date", link.ID, since.UTC().Format(time.DateOnly)).Find(&counts).Error
	})
	return
}
