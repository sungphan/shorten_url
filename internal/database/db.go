package database

import (
	"log"
	"net/url"
	"os"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// supabaseTransactionPort is the port of Supabase's pooler in transaction mode,
// which does not support prepared statements.
const supabaseTransactionPort = "6543"

// prepareDSN adds sslmode=require for Supabase hosts when the DSN sets no sslmode,
// and reports whether the DSN points at a transaction-mode pooler.
func prepareDSN(dsn string) (string, bool) {
	u, err := url.Parse(dsn)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		// Key/value DSN ("host=... port=..."): leave it as the user wrote it.
		return dsn, strings.Contains(dsn, "port="+supabaseTransactionPort)
	}
	q := u.Query()
	host := strings.ToLower(u.Hostname())
	isSupabase := strings.HasSuffix(host, ".supabase.co") || strings.HasSuffix(host, ".supabase.com")
	if isSupabase && q.Get("sslmode") == "" {
		q.Set("sslmode", "require")
		u.RawQuery = q.Encode()
	}
	return u.String(), u.Port() == supabaseTransactionPort
}

func newLogger(slowThreshold time.Duration, level logger.LogLevel) logger.Interface {
	if slowThreshold <= 0 {
		slowThreshold = time.Second
	}
	return logger.New(log.New(os.Stdout, "\r\n", log.LstdFlags), logger.Config{
		// A remote database (e.g. Supabase in another region) adds a few hundred ms
		// of network latency to every query; only warn above this threshold.
		SlowThreshold: slowThreshold,
		LogLevel:      level,
		// "Not found" is a normal outcome (unknown email, unknown short code).
		IgnoreRecordNotFoundError: true,
		Colorful:                  true,
	})
}

func open(dsn string, log logger.Interface) (*gorm.DB, error) {
	dsn, transactionPooler := prepareDSN(dsn)
	return gorm.Open(postgres.New(postgres.Config{
		DSN: dsn,
		// The transaction pooler cannot keep prepared statements between transactions.
		PreferSimpleProtocol: transactionPooler,
	}), &gorm.Config{
		// Turns unique violations into gorm.ErrDuplicatedKey.
		TranslateError: true,
		Logger:         log,
	})
}

// InitPostgres runs migrations over migrationDSN (unless autoMigrate is false),
// then opens the runtime pool on dsn. Queries slower than slowThreshold are
// logged as warnings.
func InitPostgres(dsn, migrationDSN string, autoMigrate bool, maxOpenConns int, slowThreshold time.Duration) *gorm.DB {
	if migrationDSN == "" {
		migrationDSN = dsn
	}
	if autoMigrate {
		if err := migrate(migrationDSN); err != nil {
			log.Fatal("Database migration failed: ", err)
		}
	} else {
		log.Println("DB_AUTO_MIGRATE=false: skipping database migration")
	}

	db, err := open(dsn, newLogger(slowThreshold, logger.Warn))
	if err != nil {
		log.Fatal("Failed to connect to Postgres: ", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatal(err)
	}
	if maxOpenConns <= 0 {
		maxOpenConns = 10
	}
	sqlDB.SetMaxOpenConns(maxOpenConns)
	sqlDB.SetMaxIdleConns(maxOpenConns / 2)
	// Poolers drop idle clients; recycle connections before that happens.
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)
	if err := sqlDB.Ping(); err != nil {
		log.Fatal("Failed to ping Postgres: ", err)
	}
	return db
}
