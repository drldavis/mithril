package integration_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/drldavis/mithril/internal/migrations"
	"github.com/drldavis/mithril/internal/service"
	migrate "github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMetaLegacySetupMarkerDoesNotBlockCredentialChanges(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	var me struct {
		Tenant struct {
			ID string `json:"id"`
		} `json:"tenant"`
	}
	response := h.request("GET", "/api/v1/me", "")
	requireMetaStatus(t, response, 200)
	if err := json.Unmarshal(response.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	tenantID, err := uuid.Parse(me.Tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	seedLegacySetup := func() {
		t.Helper()
		result, err := h.pool.Exec(context.Background(), `UPDATE provider_connections SET
            meta_ad_account_id = 'act_123', meta_ad_account_name = 'Pineapple Ads',
            meta_ad_account_currency = 'USD', meta_ad_account_timezone = 'America/Denver',
            meta_setup_baseline_ids = ARRAY['456']::text[]
            WHERE tenant_id = $1 AND provider = 'meta'`, tenantID)
		if err != nil || result.RowsAffected() != 1 {
			t.Fatalf("seed legacy setup: rows %d, error %v", result.RowsAffected(), err)
		}
	}
	seedLegacySetup()
	requireMetaRedirect(t, h.callback(h.authorize(), "replacement"), true)
	if got := h.state(); got.Meta.Status != "selection_required" || got.Meta.AdAccount != nil {
		t.Fatalf("legacy setup blocked authorization: %+v", got.Meta)
	}
	seedLegacySetup()
	credentials := newProviderCredentialService(h.pool, providerTestKeyring(t))
	if err := credentials.Disconnect(context.Background(), tenantID, service.ProviderMeta); err != nil {
		t.Fatal(err)
	}
	if got := h.state().Meta.Status; got != "disconnected" {
		t.Fatalf("legacy setup blocked disconnect: %s", got)
	}
}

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
	if err := runner.Migrate(3); err != nil {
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
