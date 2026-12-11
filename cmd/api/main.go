package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/sung2708/shorten_url/internal/config"
	"github.com/sung2708/shorten_url/internal/database"
	"github.com/sung2708/shorten_url/internal/router"
)

func main() {
	// "main migrate" updates the schema and exits. Deploys run it once, so
	// servers can start with DB_AUTO_MIGRATE=false and come up in seconds.
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := database.Migrate(config.MigrationDSNFromEnv()); err != nil {
			log.Fatal("Database migration failed: ", err)
		}
		return
	}
	cfg := config.NewConfigFromEnv()

	db := database.InitPostgres(cfg.PostgresDSN, cfg.MigrationDSN, cfg.DBAutoMigrate, cfg.DBMaxOpenConns, cfg.DBSlowQuery)
	rdb := database.InitRedis(cfg.RedisURL, cfg.RedisHost, cfg.RedisUser, cfg.RedisPass, cfg.RedisTLS)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	svc := router.NewServices(cfg, db, rdb)

	srv := &http.Server{
		Addr:              ":" + cfg.PORT,
		Handler:           router.Setup(cfg, svc, rdb),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
	if err := rdb.Close(); err != nil {
		log.Printf("closing redis: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}
