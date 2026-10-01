package integration_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/migrations"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
	migrate "github.com/golang-migrate/migrate/v4"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSquareMigrationUpgradesAndRollsBackWithoutReplacingFoundation(t *testing.T) {
	databaseURL := startPostgres(t)
	directory := t.TempDir()
	copyMigration := func(name string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(repositoryRoot(t), "db", "migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(directory, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	copyMigration("000001_foundation.up.sql")
	copyMigration("000001_foundation.down.sql")
	if err := migrations.Up(databaseURL, directory); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tenant := insertProviderTenant(t, pool, "org_upgrade", "Upgrade tenant")
	keyring := providerTestKeyring(t)
	credentialService := newProviderCredentialService(pool, keyring)
	merchant := "merchant"
	credential := providerTestCredential{AccessToken: "private-token", RefreshToken: "private-refresh"}
	// Seed the original foundation schema before later migrations add credential metadata.
	sealed, err := credentials.NewVault(keyring).Seal(tenant, "square", credential)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO provider_connections
		(tenant_id,provider,external_account_id,status,credentials_ciphertext,credentials_nonce,encryption_key_version)
		VALUES ($1,'square',$2,'connected',$3,$4,$5)`, tenant, merchant, sealed.Ciphertext, sealed.Nonce, sealed.KeyID); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(repositoryRoot(t), "db", "migrations", "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		copyMigration(filepath.Base(file))
	}
	if err := migrations.Up(databaseURL, directory); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(databaseURL, directory); err != nil {
		t.Fatal(err)
	}
	assertProviderCredential(t, credentialService, tenant, service.ProviderSquare, credential)
	status, err := service.NewConnectionsService(store.NewSquareStore(pool), store.NewMetaConnectionStore(pool), nil).Get(context.Background(), tenant)
	if err != nil || status.Square.Status != "connected" || status.Square.SyncStatus != "not_started" {
		t.Fatalf("upgrade status %+v %v", status, err)
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO square_oauth_attempts(state_hash,tenant_id,expires_at) VALUES ($1,$2,$3)`, []byte{1}, tenant, time.Now()); err == nil {
		t.Fatal("invalid state digest persisted")
	}
	for _, outcome := range []string{"eligible", "pending", "nonsense"} {
		_, err := pool.Exec(context.Background(), `INSERT INTO square_payments(connection_id,square_payment_id,square_location_id,provider_updated_at,amount_minor,currency,completed_at,eligibility,eligibility_reason) SELECT id,'invalid','loc',now(),100,'USD',now(),$2,'wrong_reason' FROM provider_connections WHERE tenant_id=$1`, tenant, outcome)
		if err == nil {
			t.Fatalf("invalid eligibility %s persisted", outcome)
		}
	}
	migrator, err := migrate.New("file://"+directory, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if err = migrator.Migrate(1); err != nil {
		t.Fatal(err)
	}
	_, _ = migrator.Close()
	if err := migrations.Up(databaseURL, directory); err != nil {
		t.Fatal(err)
	}
	assertProviderCredential(t, credentialService, tenant, service.ProviderSquare, credential)
}
