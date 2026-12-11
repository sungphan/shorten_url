package database

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisOptions builds client options from a redis:// or rediss:// URL when
// rawURL is set, otherwise from host, user, password and useTLS.
func RedisOptions(rawURL, host, user, password string, useTLS bool) (*redis.Options, error) {
	if rawURL != "" {
		opts, err := redis.ParseURL(rawURL)
		if err != nil {
			// Never include rawURL: it may hold the password.
			return nil, fmt.Errorf("REDIS_URL is not a valid redis:// or rediss:// URL")
		}
		return opts, nil
	}
	opts := &redis.Options{
		Addr:     host,
		Username: user,
		Password: password,
		DB:       0,
	}
	if useTLS {
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	return opts, nil
}

func InitRedis(rawURL, host, user, password string, useTLS bool) *redis.Client {
	opts, err := RedisOptions(rawURL, host, user, password, useTLS)
	if err != nil {
		log.Fatal(err)
	}
	rdb := redis.NewClient(opts)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		log.Fatalf("Failed to connect to redis: %v", err)
	}
	return rdb
}
