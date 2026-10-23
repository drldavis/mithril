package integration_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/service"
)

func TestMetaReportingMigrationRollbackPreservesExistingPayments(t *testing.T) {
	f := newReportingFixture(t)
	// Ordinary ingestion owns this row before reporting sees it.
	payment := squarePayment("existing", "location-a", f.square.clock.Now(), "customer-a")
	payment["created_at"] = f.square.clock.Now().Add(-time.Minute)
	payment["source_type"] = "CARD"
	f.square.addPayment(payment)
	if err := f.square.service.SyncTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	before := f.square.facts(t, "existing")
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	for _, migration := range []string{"000010_leads_center_uploads.down", "000008_report_uploads.down", "000007_meta_reporting.down", "000007_meta_reporting.up", "000008_report_uploads.up", "000010_leads_center_uploads.up"} {
		sql, err := os.ReadFile(filepath.Join(repositoryRoot(t), "db/migrations/"+migration+".sql"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.square.pool.Exec(context.Background(), string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	if got := f.square.facts(t, "existing"); got.AmountMinor != before.AmountMinor || got.Eligibility != before.Eligibility {
		t.Fatal("rollback altered existing payment")
	}
	if _, err := f.square.service.GetPayment(context.Background(), f.square.tenant, "a"); !errors.Is(err, service.ErrSquareNotFound) {
		t.Fatalf("reporting-only row survived rollback: %v", err)
	}
}
