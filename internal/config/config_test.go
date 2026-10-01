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
	values := validServeEnvironment()
	values["DATABASE_URL"] = secretURL
	values["PORT"] = "70000"
	_, err := config.LoadServe(environment(values))
	if err == nil {
		t.Fatal("LoadServe() error = nil, want invalid port")
	}
	if strings.Contains(err.Error(), secretURL) || strings.Contains(err.Error(), "secret-password") {
		t.Fatalf("LoadServe() error leaked DATABASE_URL: %v", err)
	}
}

func TestLoadServeUsesSafeDefaults(t *testing.T) {
	loaded, err := config.LoadServe(environment(validServeEnvironment()))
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

func TestLoadServeRejectsInvalidCredentialKeyringsWithoutLeakingKeyMaterial(t *testing.T) {
	const validKey = "MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA="
	const secretMaterial = "synthetic-secret-key-material"
	tests := []struct {
		name   string
		active string
		keys   string
	}{
		{name: "missing active key ID", keys: `{"v1":"` + validKey + `"}`},
		{name: "missing keys", active: "v1"},
		{name: "malformed JSON", active: "v1", keys: `{"v1":"` + secretMaterial},
		{name: "non-object JSON", active: "v1", keys: `[]`},
		{name: "invalid base64", active: "v1", keys: `{"v1":"` + secretMaterial + `"}`},
		{name: "wrong key length", active: "v1", keys: `{"v1":"c2hvcnQ="}`},
		{name: "empty key ID", active: "v1", keys: `{"":"` + validKey + `"}`},
		{name: "duplicate key ID", active: "v1", keys: `{"v1":"` + validKey + `","v1":"` + validKey + `"}`},
		{name: "active key absent", active: "v2", keys: `{"v1":"` + validKey + `"}`},
		{name: "trailing data", active: "v1", keys: `{"v1":"` + validKey + `"} ` + secretMaterial},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			values := validServeEnvironment()
			values["CREDENTIAL_ENCRYPTION_ACTIVE_KEY_ID"] = test.active
			values["CREDENTIAL_ENCRYPTION_KEYS"] = test.keys
			_, err := config.LoadServe(environment(values))
			if err == nil {
				t.Fatal("LoadServe() error = nil, want invalid keyring")
			}
			if strings.Contains(err.Error(), secretMaterial) || strings.Contains(err.Error(), validKey) {
				t.Fatalf("LoadServe() error leaked key material: %v", err)
			}
		})
	}
}

func validServeEnvironment() map[string]string {
	return map[string]string{
		"CLERK_SECRET_KEY":                    "sk_test_synthetic",
		"CREDENTIAL_ENCRYPTION_ACTIVE_KEY_ID": "local-v1",
		"CREDENTIAL_ENCRYPTION_KEYS":          `{"local-v1":"MDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDA="}`,
		"DATABASE_URL":                        "postgres://localhost/mithril",
	}
}

func environment(values map[string]string) config.Getenv {
	return func(key string) string { return values[key] }
}

func TestSquareConfigurationIsCompleteAndCallbackIsRestricted(t *testing.T) {
	for _, test := range []struct {
		name, environment, redirect string
		partial                     bool
		valid                       bool
	}{
		{name: "disabled", valid: true},
		{name: "sandbox", environment: "sandbox", redirect: "http://localhost:8080/oauth/square/callback", valid: true},
		{name: "production", environment: "production", redirect: "https://app.test/oauth/square/callback", valid: true},
		{name: "partial", partial: true},
		{name: "insecure production", environment: "production", redirect: "http://app.test/oauth/square/callback"},
		{name: "wrong callback", environment: "sandbox", redirect: "https://app.test/elsewhere"},
		{name: "query", environment: "sandbox", redirect: "https://app.test/oauth/square/callback?tenant=other"},
	} {
		t.Run(test.name, func(t *testing.T) {
			values := validServeEnvironment()
			if test.name != "disabled" {
				values["SQUARE_APPLICATION_ID"] = "id"
				values["SQUARE_APPLICATION_SECRET"] = "secret-square-config"
				values["SQUARE_ENVIRONMENT"] = test.environment
				values["SQUARE_REDIRECT_URI"] = test.redirect
			}
			if test.partial {
				delete(values, "SQUARE_APPLICATION_SECRET")
			}
			loaded, err := config.LoadServe(environment(values))
			if (err == nil) != test.valid {
				t.Fatalf("configuration error %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "secret-square-config") {
				t.Fatal("configuration leaked")
			}
			if test.valid && loaded.Square.Enabled() != (test.name != "disabled") {
				t.Fatal("enablement")
			}
		})
	}
}
