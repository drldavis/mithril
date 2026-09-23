package integration_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	postgrescontainer "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestFoundationMigrationEnforcesSchemaContract(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		databaseURL = startPostgres(t)
	}

	migrationsDir := filepath.Join(repositoryRoot(t), "db", "migrations")
	if err := migrations.Up(databaseURL, migrationsDir); err != nil {
		t.Fatalf("first migrations.Up() error = %v", err)
	}
	if err := migrations.Up(databaseURL, migrationsDir); err != nil {
		t.Fatalf("second migrations.Up() error = %v, want no-change success", err)
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open migrated database: %v", err)
	}
	defer pool.Close()

	var firstTenantID string
	err = pool.QueryRow(ctx, `
		INSERT INTO tenants (clerk_org_id, name)
		VALUES ('org_first', 'First Tenant')
		RETURNING id::text
	`).Scan(&firstTenantID)
	if err != nil {
		t.Fatalf("insert first tenant: %v", err)
	}

	var secondTenantID string
	err = pool.QueryRow(ctx, `
		INSERT INTO tenants (clerk_org_id, name)
		VALUES ('org_second', 'Second Tenant')
		RETURNING id::text
	`).Scan(&secondTenantID)
	if err != nil {
		t.Fatalf("insert second tenant: %v", err)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO tenants (clerk_org_id, name) VALUES ('org_empty', '   ')`); err == nil {
		t.Fatal("blank tenant name was accepted")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (tenant_id, clerk_user_id) VALUES ($1, 'user_one')`, firstTenantID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (tenant_id, clerk_user_id) VALUES ($1, 'user_one')`, secondTenantID); err == nil {
		t.Fatal("duplicate Clerk user was accepted for another tenant")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO provider_connections (tenant_id, provider, status)
		VALUES ($1, 'square', 'connected')
	`, firstTenantID); err == nil {
		t.Fatal("connected provider without credentials was accepted")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO provider_connections (tenant_id, provider, status)
		VALUES ($1, 'unsupported', 'disconnected')
	`, firstTenantID); err == nil {
		t.Fatal("unsupported provider was accepted")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, firstTenantID); err == nil {
		t.Fatal("tenant deletion ignored restrictive user foreign key")
	}
}

func startPostgres(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	container, err := postgrescontainer.Run(ctx,
		"postgres:17-alpine",
		postgrescontainer.WithDatabase("mithril_test"),
		postgrescontainer.WithUsername("postgres"),
		postgrescontainer.WithPassword("postgres"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(60*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("start PostgreSQL container: %v", err)
	}
	t.Cleanup(func() {
		terminationCtx, terminationCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer terminationCancel()
		if err := container.Terminate(terminationCtx); err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("terminate PostgreSQL container: %v", err)
		}
	})

	databaseURL, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("get PostgreSQL connection string: %v", err)
	}
	return databaseURL
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate integration test file")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(filename), "..", ".."))
}
