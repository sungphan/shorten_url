package database

import (
	"strings"
	"testing"
)

func TestRedisOptions(t *testing.T) {
	opts, err := RedisOptions("redis://red-abc123:6379", "ignored:1", "", "", false)
	if err != nil || opts.Addr != "red-abc123:6379" || opts.TLSConfig != nil {
		t.Fatalf("plain URL: %+v, %v", opts, err)
	}
	opts, err = RedisOptions("rediss://default:s3cret@example.com:6380", "", "", "", false)
	if err != nil || opts.Addr != "example.com:6380" || opts.Username != "default" || opts.Password != "s3cret" || opts.TLSConfig == nil {
		t.Fatalf("TLS URL: %+v, %v", opts, err)
	}
	opts, err = RedisOptions("", "localhost:6379", "u", "p", true)
	if err != nil || opts.Addr != "localhost:6379" || opts.Password != "p" || opts.TLSConfig == nil {
		t.Fatalf("host fields: %+v, %v", opts, err)
	}
	_, err = RedisOptions("http://user:s3cret@host", "", "", "", false)
	if err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("bad URL error must not leak the password: %v", err)
	}
}
