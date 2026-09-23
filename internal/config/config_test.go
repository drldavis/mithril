package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drldavis/mithril/internal/config"
)

func TestLoadLocalEnvironmentLoadsFileWithoutOverridingEnvironment(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("MITHRIL_EXISTING_VALUE", "environment")
	if err := os.WriteFile(".env.local", []byte("MITHRIL_FILE_VALUE=file\nMITHRIL_EXISTING_VALUE=file\n"), 0o600); err != nil {
		t.Fatalf("write .env.local: %v", err)
	}
	os.Unsetenv("MITHRIL_FILE_VALUE")
	t.Cleanup(func() { os.Unsetenv("MITHRIL_FILE_VALUE") })

	if err := config.LoadLocalEnvironment(); err != nil {
		t.Fatalf("LoadLocalEnvironment() error = %v", err)
	}
	if got := os.Getenv("MITHRIL_FILE_VALUE"); got != "file" {
		t.Fatalf("MITHRIL_FILE_VALUE = %q, want file", got)
	}
	if got := os.Getenv("MITHRIL_EXISTING_VALUE"); got != "environment" {
		t.Fatalf("MITHRIL_EXISTING_VALUE = %q, want environment", got)
	}
}

func TestLoadLocalEnvironmentAllowsMissingFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := config.LoadLocalEnvironment(); err != nil {
		t.Fatalf("LoadLocalEnvironment() error = %v", err)
	}
}

func TestLoadLocalEnvironmentReturnsSafeParseError(t *testing.T) {
	t.Chdir(t.TempDir())
	const secret = "synthetic-local-secret"
	if err := os.WriteFile(filepath.Join(".env.local"), []byte("INVALID='"+secret), 0o600); err != nil {
		t.Fatalf("write .env.local: %v", err)
	}

	err := config.LoadLocalEnvironment()
	if err == nil {
		t.Fatal("LoadLocalEnvironment() error = nil, want parse error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("LoadLocalEnvironment() error leaked file contents: %v", err)
	}
}

func TestLoadServeRequiresDatabaseURL(t *testing.T) {
	_, err := config.LoadServe(environment(map[string]string{}))
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("LoadServe() error = %v, want missing DATABASE_URL", err)
	}
}

func TestLoadServeRejectsInvalidPortWithoutLeakingDatabaseURL(t *testing.T) {
	secretURL := "postgres://secret-user:secret-password@example.test/database"
	_, err := config.LoadServe(environment(map[string]string{
		"CLERK_SECRET_KEY": "sk_test_synthetic",
		"DATABASE_URL":     secretURL,
		"PORT":             "70000",
	}))
	if err == nil {
		t.Fatal("LoadServe() error = nil, want invalid port")
	}
	if strings.Contains(err.Error(), secretURL) || strings.Contains(err.Error(), "secret-password") {
		t.Fatalf("LoadServe() error leaked DATABASE_URL: %v", err)
	}
}

func TestLoadServeUsesSafeDefaults(t *testing.T) {
	loaded, err := config.LoadServe(environment(map[string]string{
		"CLERK_SECRET_KEY": "sk_test_synthetic",
		"DATABASE_URL":     "postgres://localhost/mithril",
	}))
	if err != nil {
		t.Fatalf("LoadServe() error = %v", err)
	}
	if loaded.Port != 8080 || loaded.StaticDir != "web/dist" || loaded.Environment != "development" {
		t.Fatalf("LoadServe() = %+v, want safe development defaults", loaded)
	}
}

func TestLoadServeRequiresClerkSecretKey(t *testing.T) {
	_, err := config.LoadServe(environment(map[string]string{
		"DATABASE_URL": "postgres://localhost/mithril",
	}))
	if err == nil || !strings.Contains(err.Error(), "CLERK_SECRET_KEY") {
		t.Fatalf("LoadServe() error = %v, want missing CLERK_SECRET_KEY", err)
	}
}

func environment(values map[string]string) config.Getenv {
	return func(key string) string { return values[key] }
}
