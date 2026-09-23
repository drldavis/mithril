package migrations_test

import (
	"strings"
	"testing"

	"github.com/drldavis/mithril/internal/migrations"
)

func TestUpDoesNotExposeDatabaseCredentialsInConfigurationErrors(t *testing.T) {
	const password = "synthetic-test-password"
	databaseURL := "postgres://example:" + password + "@localhost:invalid/mithril"

	err := migrations.Up(databaseURL, t.TempDir())
	if err == nil {
		t.Fatal("Up() error = nil, want invalid database configuration")
	}
	if strings.Contains(err.Error(), password) || strings.Contains(err.Error(), databaseURL) {
		t.Fatalf("Up() error leaked DATABASE_URL: %v", err)
	}
}
