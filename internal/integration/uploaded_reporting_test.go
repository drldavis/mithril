package integration_test

import (
	"context"
	"errors"
	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/store"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/service"
)

func TestUploadedReportingFailureFreshnessAndLaterPayments(t *testing.T) {
	f := newUploadFixture(t)
	f.square.connect(t)
	f.importFiles(t, "leads", leadCSV("123,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n"))
	ctx := context.Background()
	if err := f.refresh.RefreshTenant(ctx, f.square.tenant); err != nil {
		t.Fatal(err)
	}
	before := f.report(t, "")
	assertUploadTotals(t, before, 1, 0, 0)
	f.square.clock.Advance(24 * time.Hour)
	stale := f.report(t, "")
	if stale.Leads.Status != "stale" || *stale.Leads.Reason != "refresh_overdue" {
		t.Fatalf("freshness %+v", stale.Leads)
	}
	previous := f.square.network.override
	f.square.network.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v2/payments" {
			if r.URL.Query().Get("cursor") == "second" {
				w.WriteHeader(503)
				writeMetaJSON(w, map[string]any{"errors": []any{map[string]string{"code": "INTERNAL_SERVER_ERROR"}}})
			} else {
				writeMetaJSON(w, map[string]any{"payments": []any{}, "cursor": "second"})
			}
			return true
		}
		return previous(w, r)
	}
	if err := f.refresh.RefreshDue(ctx); err == nil {
		t.Fatal("page2 failure not reported")
	}
	after := f.report(t, "")
	assertUploadTotals(t, after, 1, 0, 0)
	if after.Leads.Status != "stale" || *after.Leads.Reason != "square_refresh_failed" || !after.PaymentsCheckedThrough.Equal(*before.PaymentsCheckedThrough) {
		t.Fatal("failed refresh replaced snapshot", after)
	}
	calls := len(f.square.network.seen())
	if err := f.refresh.RefreshDue(ctx); err != nil {
		t.Fatal(err)
	}
	if len(f.square.network.seen()) != calls {
		t.Fatal("failed refresh retried before hour")
	}
	f.square.network.override = previous
	f.square.clock.Advance(time.Hour)
	f.payment("later", "private@example.test", 12345, f.square.clock.Now().Add(-time.Minute))
	if err := f.refresh.RefreshDue(ctx); err != nil {
		t.Fatal(err)
	}
	after = f.report(t, "")
	assertUploadTotals(t, after, 1, 1, 12345)
	if after.Leads.Status != "current" {
		t.Fatal(after.Leads)
	}
	calls = len(f.square.network.seen())
	f.report(t, "")
	if len(f.square.network.seen()) != calls {
		t.Fatal("report read contacted provider")
	}
}
func TestUploadedReportingPriorPayersIdentityAndCurrency(t *testing.T) {
	f := newUploadFixture(t)
	f.square.connect(t)
	f.importFiles(t, "leads", leadCSV("1,2026-09-05T12:00:00Z,456,654,false,prior@example.test,,\n2,2026-09-05T12:00:00Z,456,654,false,new@example.test,,\n3,2026-09-05T12:00:00Z,456,654,false,one@example.test,5555551234,One\n4,2026-09-05T12:00:00Z,456,654,false,two@example.test,5555551234,Two\n5,2026-09-05T12:00:00Z,456,654,false,,,\n"))
	f.payment("prior", "prior@example.test", 1000, time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC))
	f.payment("repeat", "prior@example.test", 2000, time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC))
	f.payment("new-one", "new@example.test", 3000, time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC))
	f.payment("new-two", "new@example.test", 4000, time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC))
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	r := f.report(t, "")
	assertUploadTotals(t, r, 1, 1, 7000)
	if *r.Leads.UnverifiedSubmissionCount != 3 {
		t.Fatal("uncertain leads merged", r.Leads)
	}
	f.square.network.change(func(n *squareNetwork) {
		for _, p := range n.payments {
			if p["id"] == "new-two" {
				p["updated_at"] = f.square.clock.Now()
				p["amount_money"] = map[string]any{"amount": 4000, "currency": "CAD"}
				p["total_money"] = map[string]any{"amount": 4000, "currency": "CAD"}
			}
		}
	})
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	r = f.report(t, "")
	if r.Revenue.Money != nil || *r.Revenue.Reason != "mixed_currency" || *r.Leads.ConvertedCount != 1 {
		t.Fatal("currency hid conversions", r)
	}
}
func TestUploadedReportingMerchantSwitchAndPendingCoverage(t *testing.T) {
	f := newUploadFixture(t)
	f.square.connect(t)
	f.importFiles(t, "leads", leadCSV("1,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n"))
	f.payment("pay", "private@example.test", 1000, time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC))
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	files := leadCSV("2,2026-08-05T12:00:00Z,456,654,false,new@example.test,,\n")
	p, err := f.imports.Preview(context.Background(), f.square.tenant, "leads", files, service.ReportUploadMetadata{Files: []service.ReportFileMetadata{{Index: 0, StartDate: "2026-08-01", EndDate: "2026-08-31"}}})
	if err != nil {
		t.Fatal(err)
	}
	f.accept(t, p, files, "6991d0f1-993a-4027-ae04-1880a3df929b")
	if err = f.imports.ProcessPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	r := f.report(t, "")
	assertUploadTotals(t, r, 1, 1, 1000)
	if r.ActualDateRange.StartDate != "2026-09-01" || r.Leads.Status != "stale" || *r.Leads.Reason != "processing" {
		t.Fatal("new coverage relabeled old totals", r)
	}
	f.square.network.change(func(n *squareNetwork) { n.merchant = "merchant-b"; n.payments = nil })
	merchant := "merchant-b"
	expires := f.square.clock.Now().Add(30 * 24 * time.Hour)
	grants := service.NewProviderCredentialService(store.NewProviderConnectionStore(f.square.pool), credentials.NewVault(f.square.keyring))
	if err = grants.Save(context.Background(), service.SaveProviderCredentials{TenantID: f.square.tenant, Provider: service.ProviderSquare, ExternalAccountID: &merchant, ExpiresAt: &expires, Credential: map[string]any{"access_token": "secret-access-merchant-b", "refresh_token": "secret-refresh-merchant-b", "obtained_at": f.square.clock.Now()}}); err != nil {
		t.Fatal(err)
	}
	r = f.report(t, "")
	if r.Leads.ConvertedCount != nil || r.Revenue.Money != nil || r.PaymentsCheckedThrough != nil {
		t.Fatal("old merchant exposed", r)
	}
	if err = f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	assertUploadTotals(t, f.report(t, ""), 2, 0, 0)
}

func TestUploadedReportingPendingCoverageBecomesAvailable(t *testing.T) {
	for _, test := range []struct {
		name, previousStart, previousEnd, query string
	}{
		{"explicit range", "2026-08-01", "2026-08-31", "?start_date=2026-09-01&end_date=2026-09-30"},
		{"default range", "2026-06-01", "2026-06-30", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newUploadFixture(t)
			f.square.connect(t)
			ctx := context.Background()
			files := leadCSV("1," + test.previousStart + "T12:00:00Z,456,654,false,old@example.test,,\n")
			preview, err := f.imports.Preview(ctx, f.square.tenant, "leads", files, service.ReportUploadMetadata{Timezone: "America/Denver", Files: []service.ReportFileMetadata{{Index: 0, StartDate: test.previousStart, EndDate: test.previousEnd}}})
			if err != nil {
				t.Fatal(err)
			}
			f.accept(t, preview, files, "6991d0f1-993a-4027-ae04-1880a3df929b")
			if err = f.imports.ProcessPending(ctx); err != nil {
				t.Fatal(err)
			}
			if err = f.refresh.RefreshTenant(ctx, f.square.tenant); err != nil {
				t.Fatal(err)
			}
			f.importFiles(t, "leads", leadCSV("2,2026-09-05T12:00:00Z,456,654,false,new@example.test,,\n"))
			pending := f.report(t, test.query)
			if pending.Leads.Status != "unavailable" || pending.Leads.Reason == nil || *pending.Leads.Reason != "processing" || pending.Revenue.Reason == nil || *pending.Revenue.Reason != "processing" || pending.Leads.VerifiedCount != nil || pending.Revenue.Money != nil {
				t.Fatalf("pending coverage must signal processing without old totals: %+v", pending)
			}
			gap := f.report(t, "?start_date=2026-07-01&end_date=2026-09-30")
			if gap.Leads.Reason == nil || *gap.Leads.Reason != "outside_uploaded_periods" {
				t.Fatalf("genuine gap labeled processing: %+v", gap)
			}
			if err = f.refresh.RefreshTenant(ctx, f.square.tenant); err != nil {
				t.Fatal(err)
			}
			complete := f.report(t, test.query)
			assertUploadTotals(t, complete, 1, 0, 0)
			if complete.Leads.Status != "current" || complete.Leads.Reason != nil {
				t.Fatalf("published coverage not current: %+v", complete)
			}
		})
	}
}

func TestUploadedReportingDiscardsConcurrentImport(t *testing.T) {
	f := newUploadFixture(t)
	f.square.connect(t)
	files := leadCSV("1,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n")
	f.importFiles(t, "leads", files)
	ctx := context.Background()
	if err := f.refresh.RefreshTenant(ctx, f.square.tenant); err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	previous := f.square.network.override
	var once sync.Once
	f.square.network.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v2/payments" {
			once.Do(func() { close(entered); <-release })
		}
		return previous(w, r)
	}
	done := make(chan error, 1)
	go func() { done <- f.refresh.RefreshTenant(ctx, f.square.tenant) }()
	<-entered
	f.importFiles(t, "leads", leadCSV("2,2026-09-06T12:00:00Z,456,654,false,new@example.test,,\n"))
	close(release)
	if err := <-done; !errors.Is(err, store.ErrReportingScopeChanged) {
		t.Fatal("superseded refresh published", err)
	}
	r := f.report(t, "")
	assertUploadTotals(t, r, 1, 0, 0)
	if *r.Leads.Reason != "processing" {
		t.Fatal("discarded refresh recorded provider failure", r.Leads)
	}
	f.square.network.override = previous
	if err := f.refresh.RefreshTenant(ctx, f.square.tenant); err != nil {
		t.Fatal(err)
	}
	assertUploadTotals(t, f.report(t, ""), 2, 0, 0)
}
func TestUploadedReportingTimezoneBoundariesAndEqualTiming(t *testing.T) {
	f := newUploadFixture(t)
	f.square.connect(t)
	files := leadCSV("1,2026-09-02T05:59:59Z,456,654,false,boundary@example.test,,\n2,2026-09-02T06:00:00Z,456,654,false,equal@example.test,,\n")
	f.importFiles(t, "leads", files)
	f.payment("boundary", "boundary@example.test", 1000, time.Date(2026, 9, 3, 12, 0, 0, 0, time.UTC))
	at := time.Date(2026, 9, 2, 6, 0, 0, 0, time.UTC)
	f.payment("equal", "equal@example.test", 1000, at)
	f.square.network.change(func(n *squareNetwork) {
		for _, p := range n.payments {
			if p["id"] == "equal" {
				p["card_details"] = map[string]any{"card_payment_timeline": map[string]any{"captured_at": at}}
			}
		}
	})
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	assertUploadTotals(t, f.report(t, "?start_date=2026-09-01&end_date=2026-09-01"), 1, 1, 1000)
	r := f.report(t, "?start_date=2026-09-02&end_date=2026-09-02")
	assertUploadTotals(t, r, 0, 0, 0)
	if *r.Leads.UnverifiedSubmissionCount != 1 {
		t.Fatal("equal timestamp proved conversion", r.Leads)
	}
}

func TestUploadedReportingPaginationCustomersAndNewLocations(t *testing.T) {
	f := newUploadFixture(t)
	f.square.connect(t)
	f.importFiles(t, "leads", leadCSV("1,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n"))
	f.payment("first", "private@example.test", 1000, time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC))
	f.payment("second", "private@example.test", 2000, time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC))
	previous := f.square.network.override
	f.square.network.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v2/payments" {
			return false
		}
		f.square.network.mu.Lock()
		defer f.square.network.mu.Unlock()
		if r.URL.Query().Get("cursor") == "second" {
			writeMetaJSON(w, map[string]any{"payments": f.square.network.payments[1:]})
		} else {
			writeMetaJSON(w, map[string]any{"payments": f.square.network.payments[:1], "cursor": "second"})
		}
		return true
	}
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	assertUploadTotals(t, f.report(t, ""), 1, 1, 3000)
	f.square.network.override = previous
	f.square.network.change(func(n *squareNetwork) {
		n.customers["first"] = map[string]any{"email_address": "corrected@example.test"}
		n.locations = append(n.locations, "location-b")
	})
	f.payment("third", "private@example.test", 4000, time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC))
	f.square.network.change(func(n *squareNetwork) { n.payments[len(n.payments)-1]["location_id"] = "location-b" })
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	assertUploadTotals(t, f.report(t, ""), 1, 1, 6000)
}
func TestUploadedReportingCredentialFailurePreservesReport(t *testing.T) {
	f := newUploadFixture(t)
	f.square.connect(t)
	f.importFiles(t, "leads", leadCSV("1,2026-09-05T12:00:00Z,456,654,false,private@example.test,,\n"))
	ctx := context.Background()
	if err := f.refresh.RefreshTenant(ctx, f.square.tenant); err != nil {
		t.Fatal(err)
	}
	before := f.report(t, "")
	f.square.clock.Advance(31 * 24 * time.Hour)
	previous := f.square.network.override
	f.square.network.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/oauth2/token" {
			w.WriteHeader(401)
			writeMetaJSON(w, map[string]any{"errors": []any{map[string]string{"code": "UNAUTHORIZED"}}})
			return true
		}
		return previous(w, r)
	}
	if err := f.refresh.RefreshTenant(ctx, f.square.tenant); err == nil {
		t.Fatal("expired authorization accepted")
	}
	r := f.report(t, "?start_date=2026-09-01&end_date=2026-09-30")
	assertUploadTotals(t, r, 1, 0, 0)
	if r.Leads.Status != "stale" || !r.PaymentsCheckedThrough.Equal(*before.PaymentsCheckedThrough) {
		t.Fatal("credential failure changed report", r)
	}
}

func TestUploadedReportingDSTAndLocalMonthDefault(t *testing.T) {
	f := newUploadFixture(t)
	f.square.clock.Advance(time.Date(2026, 12, 1, 0, 30, 0, 0, time.UTC).Sub(f.square.clock.Now()))
	f.square.connect(t)
	files := leadCSV("1,2026-11-01T01:30:00-06:00,456,654,false,first@example.test,,\n2,2026-11-01T01:30:00-07:00,456,654,false,second@example.test,,\n")
	p, err := f.imports.Preview(context.Background(), f.square.tenant, "leads", files, service.ReportUploadMetadata{Timezone: "America/Denver", Files: []service.ReportFileMetadata{{Index: 0, StartDate: "2026-11-01", EndDate: "2026-11-30"}}})
	if err != nil {
		t.Fatal(err)
	}
	f.accept(t, p, files, "167031fd-d2fd-4b67-8c70-63e7d0c0c1c1")
	if err = f.imports.ProcessPending(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err = f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	r := f.report(t, "")
	if *r.DateRange.StartDate != "2026-08-01" || *r.DateRange.EndDate != "2026-10-31" || r.Leads.VerifiedCount != nil {
		t.Fatal("server UTC changed local month", r)
	}
	r = f.report(t, "?start_date=2026-11-01&end_date=2026-11-01")
	assertUploadTotals(t, r, 2, 0, 0)
}
