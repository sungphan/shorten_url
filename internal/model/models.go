package model

import (
	"time"

	"gorm.io/gorm"
)

type User struct {
	gorm.Model
	Name  string `gorm:"not null" json:"name"`
	Email string `gorm:"uniqueIndex;not null" json:"email"`
	// Password holds the bcrypt hash and is never serialized.
	Password       string `gorm:"not null" json:"-"`
	ImgURL         string `json:"img_url"`
	IsActive       bool   `gorm:"default:false" json:"is_active"`
	SessionVersion uint   `gorm:"not null;default:0" json:"-"`
}

type URL struct {
	gorm.Model
	LongURL    string `gorm:"not null" json:"long_url"`
	ShortCode  string `gorm:"uniqueIndex;not null" json:"short_code"`
	UserID     *uint  `gorm:"index" json:"user_id"`
	User       *User  `gorm:"foreignKey:UserID" json:"-"`
	ClickCount int    `gorm:"default:0" json:"click_count"`
	// ExpiresAt, when set, is the moment the link stops redirecting.
	ExpiresAt *time.Time `gorm:"index" json:"expires_at"`
}

// Expired reports whether the link has passed its expiry time.
func (u *URL) Expired(now time.Time) bool {
	return u.ExpiresAt != nil && !now.Before(*u.ExpiresAt)
}

// LinkClickDaily counts the clicks of one link on one UTC day.
type LinkClickDaily struct {
	URLID uint      `gorm:"primaryKey"`
	Day   time.Time `gorm:"primaryKey;type:date"`
	Count int       `gorm:"not null;default:0"`
}

func (LinkClickDaily) TableName() string { return "link_clicks_daily" }
