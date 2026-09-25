package integration_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/drldavis/mithril/internal/migrations"
	migrate "github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMetaMigrationRollbackPreservesCredentials(t *testing.T) {
	databaseURL := startPostgres(t)
	directory := filepath.Join(repositoryRoot(t), "db", "migrations")
	for range 2 {
		if err := migrations.Up(databaseURL, directory); err != nil {
			t.Fatal(err)
		}
	}
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	h := newMetaHarness(t, pool)
	h.connect("migration")
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	runner, err := migrate.New("file://"+directory, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		sourceErr, dbErr := runner.Close()
		if sourceErr != nil || dbErr != nil {
			t.Errorf("migration close: %v %v", sourceErr, dbErr)
		}
	}()
	if err := runner.Steps(-1); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(databaseURL, directory); err != nil {
		t.Fatal(err)
	}
	h.rebuild(true)
	if state := h.state(); state.Meta.Status != "selection_required" || state.Meta.AdAccount != nil || state.Meta.Dataset != nil {
		t.Fatalf("reapplied state: %+v", state.Meta)
	}
	requireMetaStatus(t, h.request("GET", metaBase+"/assets", ""), 200)
}
