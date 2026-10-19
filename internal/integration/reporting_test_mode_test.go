package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/background"
	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/meta"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/square"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

func reportingTestService(f *reportingFixture, environment string, squareService *service.SquareService) *service.ReportingTestService {
	client := meta.NewClientWithHTTP(meta.Config{AppID: "1234", AppSecret: "synthetic-meta-secret"}, f.boundary.server.Client().Transport, f.boundary.server.URL+"/v25.0")
	grants := service.NewProviderCredentialService(store.NewProviderConnectionStore(f.square.pool), credentials.NewVault(f.square.keyring))
	return service.NewReportingTestService(store.NewReportingStore(f.square.pool), grants, client, squareService, environment, f.square.clock.Now)
}
func installTestLeadResponses(f *reportingFixture) {
	original := f.boundary.override
	f.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v25.0/321/leadgen_forms":
			writeMetaJSON(w, map[string]any{"data": []any{map[string]string{"id": "654"}}})
			return true
		case "/v25.0/654":
			writeMetaJSON(w, map[string]any{"id": "654", "page": map[string]string{"id": "321"}})
			return true
		case "/v25.0/654/test_leads":
			if f.fail {
				w.WriteHeader(503)
				writeMetaJSON(w, map[string]any{"error": map[string]int{"code": 4}})
			} else {
				writeMetaJSON(w, map[string]any{"data": f.leads})
			}
			return true
		}
		return original(w, r)
	})
}

func TestReportingTestModeSameDayMatchesWithoutChangingSavedReport(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	before := f.get(t)
	savedDate := before.RequestedRange.StartDate
	readSaved := func() service.LeadReport {
		got, err := f.report.Get(context.Background(), f.square.tenant, service.LeadReportQuery{StartDate: savedDate, EndDate: savedDate})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	connections := service.NewConnectionsService(store.NewSquareStore(f.square.pool), store.NewMetaConnectionStore(f.square.pool), f.square.clock.Now)
	beforeConnections, err := connections.Get(context.Background(), f.square.tenant)
	if err != nil {
		t.Fatal(err)
	}
	f.leadTime = f.square.clock.Now().Add(-time.Hour)
	f.leads = []map[string]any{reportingLead("100", f.leadTime, "private@example.test")}
	delete(f.leads[0], "ad_id")
	delete(f.leads[0], "is_organic")
	f.payments(t, 2000, 3000)
	// Keep both sandbox receipts after today's lead and before the fixed as-of.
	f.square.network.change(func(n *squareNetwork) {
		for i, p := range n.payments {
			at := f.leadTime.Add(time.Duration(i+1) * 10 * time.Minute)
			p["created_at"] = at.Add(-time.Minute).Format(time.RFC3339Nano)
			p["updated_at"] = at
		}
	})
	installTestLeadResponses(f)
	testMode := reportingTestService(f, "development", f.square.service)
	for range 2 {
		got, err := testMode.Run(context.Background(), f.square.tenant)
		if err != nil {
			t.Fatal(err)
		}
		if got.Mode != "test" || got.SubmittedLeadCount != 1 || got.VerifiedLeadCount != 1 || got.ConvertedLeadCount != 1 || got.ConversionRate == nil || *got.ConversionRate != 1 || got.MatchedGrossRevenue == nil || got.MatchedGrossRevenue.AmountMinor != 5000 || got.Spend != nil || got.SpendAvailability.Status != "unavailable" {
			t.Fatalf("unexpected test result: %+v", got)
		}
		encoded, _ := json.Marshal(got)
		if strings.Contains(string(encoded), "private@example.test") || strings.Contains(string(encoded), "page-grant") {
			t.Fatal("output leaked source data")
		}
	}
	afterConnections, err := connections.Get(context.Background(), f.square.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, readSaved()) || !reflect.DeepEqual(beforeConnections, afterConnections) {
		t.Fatal("test run changed published report or freshness")
	}
	// Failure yields no successful or partially calculated report.
	f.fail = true
	got, err := testMode.Run(context.Background(), f.square.tenant)
	if err == nil || got.Mode != "" || got.MatchedGrossRevenue != nil {
		t.Fatal("failure exposed a successful report")
	}
	if !reflect.DeepEqual(before, readSaved()) {
		t.Fatal("test failure changed normal saved results")
	}
}

func TestReportingTestModeRefusesProductionAndOtherTenant(t *testing.T) {
	f := newReportingFixture(t)
	installTestLeadResponses(f)
	f.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		t.Error("provider should not be contacted")
		w.WriteHeader(503)
		return true
	})
	if _, err := reportingTestService(f, "production", f.square.service).Run(context.Background(), f.square.tenant); !errors.Is(err, service.ErrReportingTestDisabled) {
		t.Fatal(err)
	}
	productionSquare := service.NewSquareService(store.NewSquareStore(f.square.pool), credentials.NewVault(f.square.keyring), square.NewClient(square.Options{Environment: "production"}), f.square.clock.Now)
	if _, err := reportingTestService(f, "development", productionSquare).Run(context.Background(), f.square.tenant); !errors.Is(err, service.ErrReportingTestDisabled) {
		t.Fatal(err)
	}
	if got, err := reportingTestService(f, "development", f.square.service).Run(context.Background(), uuid.New()); err == nil || got.Mode != "" {
		t.Fatal("other tenant accessed test data")
	}
}

func TestReportingTestModePriorCustomerAndMissingIdentifiers(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 5000)
	f.square.network.change(func(n *squareNetwork) {
		for _, p := range n.payments {
			at := f.leadTime.Add(-time.Hour)
			p["created_at"] = at.Add(-time.Minute).Format(time.RFC3339Nano)
			p["updated_at"] = at
		}
	})
	f.leads = append(f.leads, reportingLead("101", f.leadTime, ""))
	installTestLeadResponses(f)
	got, err := reportingTestService(f, "development", f.square.service).Run(context.Background(), f.square.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if got.VerifiedLeadCount != 0 || got.ConvertedLeadCount != 0 || got.UnverifiedSubmissionCount != 1 || got.MatchedGrossRevenue.AmountMinor != 0 || got.ConversionRate != nil {
		t.Fatalf("prior payer/missing contact misclassified: %+v", got)
	}
}

func TestReportingTestModeStartupLogsOnlyAggregateResults(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	installTestLeadResponses(f)
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	ticks := make(chan time.Time)
	close(ticks)
	if err := background.RunMetaReportingTest(context.Background(), reportingTestService(f, "development", f.square.service), logger, ticks); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), `"mode":"test"`) || !strings.Contains(output.String(), `"converted_lead_count":1`) || strings.Contains(output.String(), "private@example.test") || strings.Contains(output.String(), "page-grant") {
		t.Fatal("test startup output absent or unsafe")
	}
	if got := f.get(t); got.AsOf != nil || got.ConvertedLeadCount != nil {
		t.Fatal("startup published test data into normal report")
	}
}

func TestReportingTestModeMixedCurrencyAndAmbiguousContacts(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 5000)
	installTestLeadResponses(f)
	f.square.network.change(func(n *squareNetwork) {
		for _, p := range n.payments {
			p["total_money"] = map[string]any{"amount": 5000, "currency": "CAD"}
			p["amount_money"] = map[string]any{"amount": 5000, "currency": "CAD"}
		}
	})
	testMode := reportingTestService(f, "development", f.square.service)
	got, err := testMode.Run(context.Background(), f.square.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if got.ConvertedLeadCount != 1 || got.MatchedGrossRevenue != nil || got.RevenueAvailability.Reason != "mixed_currency" {
		t.Fatal("mixed currency was combined")
	}
	for _, name := range []string{"Person One", "Person Two"} {
		lead := reportingLead("101", f.leadTime, "private@example.test")
		if name == "Person Two" {
			lead["id"] = "102"
		}
		lead["field_data"] = []any{map[string]any{"name": "email", "values": []string{"private@example.test"}}, map[string]any{"name": "full_name", "values": []string{name}}}
		f.leads = append(f.leads, lead)
	}
	got, err = testMode.Run(context.Background(), f.square.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if got.VerifiedLeadCount != 0 || got.ConvertedLeadCount != 0 || got.UnverifiedSubmissionReasons["identity_conflict"] != 3 {
		t.Fatal("ambiguous people were matched")
	}
}

func TestReportingTestModeMissingGrantsAndReconnectFence(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	installTestLeadResponses(f)
	testMode := reportingTestService(f, "development", f.square.service)
	original := f.boundary.override
	replaced := false
	f.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/654/test_leads" && !replaced {
			replaced = true
			grants := service.NewProviderCredentialService(store.NewProviderConnectionStore(f.square.pool), credentials.NewVault(f.square.keyring))
			var credential map[string]any
			metadata, err := grants.Load(context.Background(), f.square.tenant, service.ProviderMeta, &credential)
			if err != nil {
				t.Fatal(err)
			}
			credential["token_type"] = "USER"
			tokenType := "USER"
			err = grants.Save(context.Background(), service.SaveProviderCredentials{TenantID: f.square.tenant, Provider: service.ProviderMeta, ExternalAccountID: metadata.ExternalAccountID, MetaTokenType: &tokenType, ExpiresAt: metadata.ExpiresAt, Credential: credential})
			if err != nil {
				t.Fatal(err)
			}
		}
		return original(w, r)
	})
	got, err := testMode.Run(context.Background(), f.square.tenant)
	if !errors.Is(err, store.ErrReportingScopeChanged) || got.Mode != "" {
		t.Fatalf("reconnect did not fence result: %v", err)
	}
	got, err = testMode.Run(context.Background(), f.square.tenant)
	if !errors.Is(err, service.ErrReportingLeadAccess) || got.Mode != "" {
		t.Fatalf("missing grant treated as an empty report: %v", err)
	}
}
