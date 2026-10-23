package integration_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
)

func executeUploadMigration(t *testing.T, f *reportingFixture, direction string) {
	t.Helper()
	migrations := []string{"000008_report_uploads.up", "000010_leads_center_uploads.up"}
	if direction == "down" {
		migrations = []string{"000010_leads_center_uploads.down", "000008_report_uploads.down"}
	}
	for _, migration := range migrations {
		data, err := os.ReadFile(filepath.Join(repositoryRoot(t), "db/migrations/"+migration+".sql"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.square.pool.Exec(context.Background(), string(data)); err != nil {
			t.Fatal(err)
		}
	}
}
func TestReportUploadsMigrationPreservesLegacyContactsAndWrites(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	ctx := context.Background()
	if err := f.refresh.RefreshTenant(ctx, f.square.tenant); err != nil {
		t.Fatal(err)
	}
	before, err := f.report.Get(ctx, f.square.tenant, service.LeadReportQuery{})
	if err != nil {
		t.Fatal(err)
	}
	executeUploadMigration(t, f, "down")
	executeUploadMigration(t, f, "up")
	after, err := f.report.Get(ctx, f.square.tenant, service.LeadReportQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if before.VerifiedLeadCount == nil || after.VerifiedLeadCount == nil || *before.VerifiedLeadCount != *after.VerifiedLeadCount {
		t.Fatal("migration changed report")
	}
	// A subsequent legacy refresh decrypts retained contacts and updates the new keys.
	if err = f.refresh.RefreshTenant(ctx, f.square.tenant); err != nil {
		t.Fatal(err)
	}
	sources, err := service.NewReportingReadService(store.NewReportingStore(f.square.pool), f.square.clock.Now).Sources(ctx, f.square.tenant)
	if err != nil || sources.Leads.LatestImport != nil || len(sources.Leads.UploadedPeriods) != 0 {
		t.Fatal("legacy facts relabeled as uploads", sources, err)
	}
}
func TestReportUploadsRollbackRefusesUploadedFacts(t *testing.T) {
	f := newUploadFixture(t)
	f.importFiles(t, "leads", leadCSV("123,2026-09-05T12:00:00Z,456,654,false,x@example.test,,\n"))
	data, err := os.ReadFile(filepath.Join(repositoryRoot(t), "db/migrations/000008_report_uploads.down.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.square.pool.Exec(context.Background(), string(data)); err == nil {
		t.Fatal("rollback silently deleted imports")
	}
	sources, err := f.reads.Sources(context.Background(), f.square.tenant)
	if err != nil || len(sources.Leads.UploadedPeriods) != 1 {
		t.Fatal("failed rollback altered data", err)
	}
}
