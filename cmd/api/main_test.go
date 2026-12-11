package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestMigrateDoesNotRequireServerConfig(t *testing.T) {
	if os.Getenv("TEST_MIGRATE_COMMAND") == "1" {
		os.Args = []string{"api", "migrate"}
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestMigrateDoesNotRequireServerConfig$")
	cmd.Dir = t.TempDir()
	cmd.Env = []string{
		"TEST_MIGRATE_COMMAND=1",
		"DATABASE_URL=postgres://127.0.0.1:1/test?sslmode=disable&connect_timeout=1",
	}
	output, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(output), "Database migration failed") || strings.Contains(string(output), "Required environment variable") {
		t.Fatalf("migrate did not reach the database: %v\n%s", err, output)
	}
}
