package config

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestRequiredConfigRejectsBlank(t *testing.T) {
	if os.Getenv("TEST_BLANK_CONFIG") == "1" {
		NewConfig("JWT_SECRET", "")
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRequiredConfigRejectsBlank$")
	cmd.Env = append(os.Environ(), "TEST_BLANK_CONFIG=1", "JWT_SECRET=  ")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "JWT_SECRET") {
		t.Fatalf("blank secret accepted: %v %s", err, out)
	}
}

func TestMigrationDSNFromEnv(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("DATABASE_URL", "postgres://database")
	t.Setenv("DIRECT_URL", "")
	t.Setenv("POSTGRES_DB", "")
	t.Setenv("REDIS_URL", "")
	t.Setenv("REDIS_HOST", "")
	t.Setenv("JWT_SECRET", "")
	if got := MigrationDSNFromEnv(); got != "postgres://database" {
		t.Fatalf("DATABASE_URL: got %q", got)
	}
	t.Setenv("DIRECT_URL", "postgres://migration")
	if got := MigrationDSNFromEnv(); got != "postgres://migration" {
		t.Fatalf("DIRECT_URL: got %q", got)
	}
	t.Setenv("DIRECT_URL", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("POSTGRES_DB", "postgres://legacy")
	if got := MigrationDSNFromEnv(); got != "postgres://legacy" {
		t.Fatalf("POSTGRES_DB: got %q", got)
	}
}

func TestRenderHostnameIsBlocked(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("DATABASE_URL", "postgres://database")
	t.Setenv("REDIS_URL", "redis://localhost:6379")
	t.Setenv("JWT_SECRET", "test")
	t.Setenv("PUBLIC_BASE_URL", "https://rutgon.site")
	t.Setenv("BLOCKED_HOSTS", "another.example")
	t.Setenv("RENDER_EXTERNAL_HOSTNAME", "tinyr-lvnj.onrender.com")
	cfg := NewConfigFromEnv()
	for _, want := range []string{"rutgon.site", "tinyr-lvnj.onrender.com", "another.example"} {
		found := false
		for _, host := range cfg.BlockedHosts {
			if host == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing blocked host %q", want)
		}
	}
}

func TestPublicOrigin(t *testing.T) {
	for _, suffix := range []string{"?preview=true", "#top", "?", "#", "/path", ":0", ":65536"} {
		if _, err := publicOriginHost("https://example.com" + suffix); err == nil {
			t.Errorf("accepted %s", suffix)
		}
	}
	if _, err := publicOriginHost("https://name@example.com"); err == nil {
		t.Error("accepted userinfo")
	}
	if host, err := publicOriginHost("http://localhost:8080"); err != nil || host != "localhost" {
		t.Fatal(host, err)
	}
}
