package repository

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sung2708/shorten_url/internal/model"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestEscapeLike(t *testing.T) {
	if got := escapeLike(`50%_off\now`); got != `50\%\_off\\now` {
		t.Fatalf("got %q", got)
	}
}

func linkTestDB(t testing.TB) (*gorm.DB, *gorm.DB, string, model.URL) {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_URL to a disposable PostgreSQL database")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("TEST_POSTGRES_URL must be a PostgreSQL URL")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	adminSQL, _ := admin.DB()
	t.Cleanup(func() { adminSQL.Close() })
	schema := fmt.Sprintf("test_delete_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP SCHEMA " + schema + " CASCADE") })
	q := u.Query()
	q.Set("search_path", schema)
	q.Set("application_name", schema)
	u.RawQuery = q.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&model.User{}, &model.URL{}, &model.LinkClickDaily{}); err != nil {
		t.Fatal(err)
	}
	user := model.User{Name: "test", Email: "test@example.com"}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	link := model.URL{LongURL: "https://example.com", ShortCode: "test", UserID: &user.ID}
	if err := db.Create(&link).Error; err != nil {
		t.Fatal(err)
	}

	return db, admin, schema, link
}

func TestLinkReadSnapshot(t *testing.T) {
	db, _, _, link := linkTestDB(t)
	repo := NewURLRepository(db)
	ctx := context.Background()
	owner := *link.UserID
	err := repo.snapshot(ctx, func(tx *gorm.DB) error {
		var before, after model.URL
		if err := tx.First(&before, link.ID).Error; err != nil {
			return err
		}
		if err := repo.IncrementClicks(ctx, link.ID); err != nil {
			return err
		}
		if err := tx.First(&after, link.ID).Error; err != nil {
			return err
		}
		if after.ClickCount != before.ClickCount {
			return errors.New("click became visible within snapshot")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	links, total, err := repo.ListByUser(ctx, owner, LinkQuery{Limit: 20})
	if err != nil || total != 1 || len(links) != 1 || links[0].ClickCount != 1 {
		t.Fatal(links, total, err)
	}
	got, counts, err := repo.LinkStats(ctx, link.ShortCode, owner, time.Now().Add(-24*time.Hour))
	if err != nil || got.ClickCount != 1 || len(counts) != 1 || counts[0].Count != 1 {
		t.Fatal(got, counts, err)
	}
}

func TestClickDeadlineReleasesBlockedWriter(t *testing.T) {
	db, _, _, link := linkTestDB(t)
	lock := db.Begin()
	defer lock.Rollback()
	if err := lock.Exec("SELECT id FROM urls WHERE id = ? FOR UPDATE", link.ID).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	repo := NewURLRepository(db)
	err := repo.IncrementClicks(ctx, link.ID)
	if err == nil || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("unexpected click result %v, context %v", err, ctx.Err())
	}
	if err := lock.Rollback().Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.IncrementClicks(context.Background(), link.ID); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteWaitsForConcurrentClick(t *testing.T) {
	db, admin, schema, link := linkTestDB(t)
	click := db.Begin()
	defer click.Rollback()
	if err := click.Exec("UPDATE urls SET click_count = click_count + 1 WHERE id = ?", link.ID).Error; err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- NewURLRepository(db).Delete(context.Background(), link.ShortCode, link.ID, *link.UserID)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int64
		if err := admin.Raw("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND application_name = ? AND wait_event_type = 'Lock' AND query ILIKE '%urls%'", schema).Scan(&waiting).Error; err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			click.Rollback()
			t.Fatal("delete did not block on the concurrent click")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := click.Exec("INSERT INTO link_clicks_daily (url_id, day, count) VALUES (?, CURRENT_DATE, 1)", link.ID).Error; err != nil {
		click.Rollback()
		t.Fatal(err)
	}
	if err := click.Commit().Error; err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := NewURLRepository(db).IncrementClicks(context.Background(), link.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("click on deleted link: %v", err)
	}
	var count int64
	if err := db.Model(&model.LinkClickDaily{}).Where("url_id = ?", link.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("found %d orphaned click rows", count)
	}
}

func BenchmarkClick(b *testing.B) {
	for _, n := range []int{1, 32} {
		b.Run(fmt.Sprintf("links-%d", n), func(b *testing.B) {
			db, _, _, first := linkTestDB(b)
			pool, _ := db.DB()
			pool.SetMaxOpenConns(5)
			ids := []uint{first.ID}
			for i := 1; i < n; i++ {
				link := model.URL{ShortCode: fmt.Sprintf("link%d", i), LongURL: first.LongURL}
				if err := db.Create(&link).Error; err != nil {
					b.Fatal(err)
				}
				ids = append(ids, link.ID)
			}
			repo := NewURLRepository(db)
			var seq atomic.Uint64
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					if err := repo.IncrementClicks(b.Context(), ids[seq.Add(1)%uint64(n)]); err != nil {
						b.Error(err)
						return
					}
				}
			})
			b.StopTimer()
			var totals struct{ AllClicks, Daily int }
			if err := db.Raw("SELECT (SELECT SUM(click_count) FROM urls) AS all_clicks, SUM(count) AS daily FROM link_clicks_daily").Scan(&totals).Error; err != nil || totals.AllClicks != b.N || totals.Daily != b.N {
				b.Fatal(err, totals, b.N)
			}
		})
	}
}
