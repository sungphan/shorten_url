package database

import (
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func migrationTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_URL to a disposable PostgreSQL database")
	}
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("TEST_POSTGRES_URL must be a PostgreSQL URL")
	}
	admin, err := open(dsn, logger.Default.LogMode(logger.Silent))
	if err != nil {
		t.Fatal(err)
	}
	adminSQL, err := admin.DB()
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("test_migrations_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP SCHEMA " + schema + " CASCADE"); adminSQL.Close() })
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := open(u.String(), logger.Default.LogMode(logger.Silent))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return db
}

func TestMigrationsConcurrentAndRepeat(t *testing.T) {
	db := migrationTestDB(t)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- applyMigrations(db) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := applyMigrations(db); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Raw("SELECT count(*) FROM tinyr_schema_migrations").Scan(&count).Error; err != nil || count != 1 {
		t.Fatalf("migration count %d: %v", count, err)
	}
	if err := db.Exec("INSERT INTO users (name, email, password) VALUES ('test', 'test@example.com', '')").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE tinyr_schema_migrations SET checksum = 'wrong'").Error; err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(db); err == nil {
		t.Fatal("changed migration accepted")
	}
}

func TestMigrationsRejectExistingSchema(t *testing.T) {
	db := migrationTestDB(t)
	if err := db.Exec("CREATE TABLE users (id bigint PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(db); err == nil {
		t.Fatal("existing untracked schema accepted")
	}
	var name string
	if err := db.Raw("SELECT to_regclass('users')::text").Scan(&name).Error; err != nil || name == "" {
		t.Fatalf("existing table changed: %q %v", name, err)
	}
}
