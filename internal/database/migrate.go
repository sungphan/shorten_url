package database

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrate runs the versioned SQL migrations in a transaction.
func Migrate(dsn string) error { return migrate(dsn) }

func migrate(dsn string) error {
	db, err := open(dsn, newLogger(time.Minute, logger.Error))
	if err != nil {
		return err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	return applyMigrations(db)
}

func applyMigrations(db *gorm.DB) error {
	files, err := migrationFiles.ReadDir("migrations")
	if err != nil {
		return err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(746642291)").Error; err != nil {
			return err
		}
		if err := tx.Exec("CREATE TABLE IF NOT EXISTS tinyr_schema_migrations (version text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())").Error; err != nil {
			return err
		}
		if err := tx.Exec("ALTER TABLE tinyr_schema_migrations ENABLE ROW LEVEL SECURITY").Error; err != nil {
			return err
		}
		var appliedVersions []string
		if err := tx.Raw("SELECT version FROM tinyr_schema_migrations").Scan(&appliedVersions).Error; err != nil {
			return err
		}
		for _, version := range appliedVersions {
			found := false
			for _, file := range files {
				if file.Name() == version {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("database has unknown migration %s", version)
			}
		}
		for _, file := range files {
			name := file.Name()
			contents, err := migrationFiles.ReadFile("migrations/" + name)
			if err != nil {
				return err
			}
			checksum := fmt.Sprintf("%x", sha256.Sum256(contents))
			var applied struct{ Checksum string }
			result := tx.Raw("SELECT checksum FROM tinyr_schema_migrations WHERE version = ?", name).Scan(&applied)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected > 0 {
				if applied.Checksum != checksum {
					return fmt.Errorf("migration %s has changed after being applied", name)
				}
				continue
			}
			if name == "0001_initial.sql" {
				for _, table := range []string{"users", "urls", "link_clicks_daily", "otps", "password_reset_jobs"} {
					if tx.Migrator().HasTable(table) {
						return fmt.Errorf("existing table %s: use a new database or migrate existing data after backup", table)
					}
				}
			}
			// shortcut: SQL files must use simple statements without semicolons in literals; use a SQL parser if that changes.
			for _, statement := range strings.Split(string(contents), ";") {
				if strings.TrimSpace(statement) != "" {
					if err := tx.Exec(statement).Error; err != nil {
						return fmt.Errorf("migration %s: %w", name, err)
					}
				}
			}
			if err := tx.Exec("INSERT INTO tinyr_schema_migrations (version, checksum) VALUES (?, ?)", name, checksum).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
