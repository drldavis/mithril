package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/meta"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
)

type reportingFixture struct {
	square       *squareFixture
	boundary     *metaBoundary
	refresh      *service.ReportingRefreshService
	report       *service.LeadReportService
	leadTime     time.Time
	leads        []map[string]any
	fail         bool
	failureDelay time.Duration
	spend        []map[string]any
	connection   *service.MetaConnectionService
}

func newReportingFixture(t *testing.T, at ...time.Time) *reportingFixture {
	t.Helper()
	f := &reportingFixture{square: newSquareFixture(t), spend: []map[string]any{}}
	if len(at) > 0 {
		f.square.clock.Advance(at[0].Sub(f.square.clock.Now()))
	}
	f.square.connect(t)
	f.square.network.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v2/payments" {
			return false
		}
		f.square.network.mu.Lock()
		defer f.square.network.mu.Unlock()
		rows := []map[string]any{}
		lower, _ := time.Parse(time.RFC3339Nano, r.URL.Query().Get("updated_at_begin_time"))
		upper, _ := time.Parse(time.RFC3339Nano, r.URL.Query().Get("updated_at_end_time"))
		if upper.IsZero() {
			upper, _ = time.Parse(time.RFC3339Nano, r.URL.Query().Get("end_time"))
		}
		for _, p := range f.square.network.payments {
			updated := p["updated_at"].(time.Time)
			if p["location_id"] == r.URL.Query().Get("location_id") && !updated.Before(lower) && !updated.After(upper) {
				rows = append(rows, p)
			}
		}
		writeMetaJSON(w, map[string]any{"payments": rows})
		return true
	}
	f.leadTime = f.square.clock.Now().Add(-14 * 24 * time.Hour).Truncate(time.Second)
	f.leads = []map[string]any{reportingLead("100", f.leadTime, "private@example.test")}
	f.boundary = &metaBoundary{t: t}
	f.boundary.override = func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v25.0/debug_token":
			if strings.Contains(r.URL.Query().Get("input_token"), "client-system") || strings.Contains(r.URL.Query().Get("input_token"), "partner") {
				inspection := validMetaInspection()
				inspection["user_id"] = "654"
				inspection["scopes"] = []string{"ads_read", "ads_management", "business_management", "leads_retrieval", "pages_show_list", "pages_read_engagement", "pages_manage_ads"}
				writeMetaJSON(w, map[string]any{"data": inspection})
				return true
			}
			if token := r.URL.Query().Get("input_token"); !strings.Contains(token, "partner") && !strings.Contains(token, "client-system") {
				inspection := userMetaInspection()
				inspection["expires_at"] = f.square.clock.Now().Add(60 * 24 * time.Hour).Unix()
				writeMetaJSON(w, map[string]any{"data": inspection})
				return true
			}
			return false
		case "/v25.0/999/owned_pages":
			writeMetaJSON(w, map[string]any{"data": []any{map[string]string{"id": "321"}}})
			return true
		case "/v25.0/999/client_pages":
			writeMetaJSON(w, map[string]any{"data": []any{}})
			return true
		case "/v25.0/321/assigned_users":
			if r.Method == http.MethodPost {
				writeMetaJSON(w, map[string]bool{"success": true})
			} else {
				writeMetaJSON(w, map[string]any{"data": []any{}})
			}
			return true
		case "/v25.0/654/accounts":
			if r.Header.Get("Authorization") != "Bearer synthetic-client-system-token" {
				t.Error("worker did not discover Pages with system user")
			}
			fallthrough
		case "/v25.0/789/accounts":
			writeMetaJSON(w, map[string]any{"data": []any{map[string]string{"id": "321", "access_token": "page-grant"}}})
			return true
		case "/v25.0/act_123/ads":
			if f.fail {
				f.square.clock.Advance(f.failureDelay)
				w.WriteHeader(503)
				writeMetaJSON(w, map[string]any{"error": map[string]int{"code": 4}})
				return true
			}
			writeMetaJSON(w, map[string]any{"data": []any{map[string]any{"id": "456", "account_id": "123", "created_time": f.leadTime.Add(-24 * time.Hour).Format(time.RFC3339), "updated_time": f.leadTime.Add(-24 * time.Hour).Format(time.RFC3339), "creative": map[string]any{"id": "789", "object_story_spec": map[string]any{"page_id": "321", "link_data": map[string]any{"call_to_action": map[string]any{"value": map[string]any{"lead_gen_form_id": "654"}}}}}}}})
			return true
		case "/v25.0/456/leads":
			writeMetaJSON(w, map[string]any{"data": f.leads})
			return true
		case "/v25.0/act_123/insights":
			writeMetaJSON(w, map[string]any{"data": f.spend})
			return true
		}
		return false
	}
	f.boundary.server = httptest.NewServer(http.HandlerFunc(f.boundary.serve))
	t.Cleanup(f.boundary.server.Close)
	client := meta.NewClientWithHTTP(meta.Config{AppID: "1234", AppSecret: "synthetic-meta-secret", LoginConfigID: "5678", PartnerBusinessID: "9876", PartnerSystemUserToken: "synthetic-partner-token", RedirectURI: "https://mithril.test/oauth/meta/callback"}, f.boundary.server.Client().Transport, f.boundary.server.URL+"/v25.0")
	vault := credentials.NewVault(f.square.keyring)
	grants := service.NewProviderCredentialService(store.NewProviderConnectionStore(f.square.pool), vault)
	connection := service.NewMetaConnectionService(store.NewMetaConnectionStore(f.square.pool), grants, client, f.square.clock.Now)
	f.connection = connection
	attempt, err := connection.Authorize(context.Background(), f.square.tenant, "setup")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = connection.Complete(context.Background(), attempt.State, attempt.Binding, "reporting", false); err != nil {
		t.Fatal(err)
	}
	if _, err = connection.Select(context.Background(), f.square.tenant, "act_123"); err != nil {
		t.Fatal(err)
	}
	storage := store.NewReportingStore(f.square.pool)
	f.refresh = service.NewReportingRefreshService(storage, grants, vault, client, f.square.service, f.square.clock.Now)
	f.report = service.NewLeadReportService(storage, f.square.clock.Now)
	return f
}
func reportingLead(id string, at time.Time, email string) map[string]any {
	return map[string]any{"id": id, "ad_id": "456", "form_id": "654", "created_time": at.Format(time.RFC3339), "is_organic": false, "field_data": []any{map[string]any{"name": "email", "values": []string{email}}}}
}
func (f *reportingFixture) payments(t *testing.T, amounts ...int64) {
	t.Helper()
	rows := []map[string]any{}
	for i, amount := range amounts {
		at := f.leadTime.Add(time.Duration(i+1) * 24 * time.Hour)
		p := squarePayment(string(rune('a'+i)), "location-a", at, "customer-a")
		p["created_at"] = at.Add(-time.Minute).Format(time.RFC3339Nano)
		p["source_type"] = "CARD"
		p["total_money"] = map[string]any{"amount": amount, "currency": "USD"}
		rows = append(rows, p)
	}
	f.square.network.change(func(n *squareNetwork) { n.payments = rows })
}
func (f *reportingFixture) get(t *testing.T) service.LeadReport {
	t.Helper()
	day := f.leadTime.In(mustReportingZone(t)).Format(time.DateOnly)
	result, err := f.report.Get(context.Background(), f.square.tenant, service.LeadReportQuery{StartDate: day, EndDate: day})
	if err != nil {
		t.Fatal(err)
	}
	return result
}
func mustReportingZone(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/Denver")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestMetaReportingStoresMatchingAndPreservesResultsOnFailure(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 20000, 80000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	report := f.get(t)
	if report.VerifiedLeadCount == nil || *report.VerifiedLeadCount != 1 || *report.ConvertedLeadCount != 1 || report.MatchedGrossRevenue.AmountMinor != 100000 || report.Spend.AmountMinor != 0 {
		t.Fatalf("unexpected saved result: %+v", report)
	}
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t); got.MatchedGrossRevenue.AmountMinor != 100000 || *got.ConvertedLeadCount != 1 {
		t.Fatal("refresh duplicated totals")
	}
	f.report = service.NewLeadReportService(store.NewReportingStore(f.square.pool), f.square.clock.Now)
	f.fail = true
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err == nil {
		t.Fatal("provider failure accepted")
	}
	stale := f.get(t)
	if stale.ConversionAvailability.Status != "stale" || stale.MatchedGrossRevenue.AmountMinor != 100000 || !stale.AsOf.Equal(*report.AsOf) {
		t.Fatal("failed refresh lost previous report")
	}
	status, err := f.square.status.Get(context.Background(), f.square.tenant)
	if err != nil || status.Meta.ReportingStatus != "stale" || status.Meta.LastReportedAt == nil {
		t.Fatal("connection freshness not backed by saved report")
	}
	other, err := f.report.Get(context.Background(), f.square.other, service.LeadReportQuery{})
	if err != nil || other.VerifiedLeadCount != nil {
		t.Fatal("cross-tenant report")
	}
}

func TestMetaReportingRevisesCustomerMatchesAndZeroAvailability(t *testing.T) {
	f := newReportingFixture(t)
	before := f.get(t)
	if before.VerifiedLeadCount != nil || before.Spend != nil {
		t.Fatal("unavailable presented as zero")
	}
	f.payments(t, 20000)
	f.leads = append(f.leads, reportingLead("101", f.leadTime.Add(time.Hour), "private@example.test"))
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t); *got.VerifiedLeadCount != 1 || got.MatchedGrossRevenue.AmountMinor != 20000 {
		t.Fatal("duplicate lead counted twice")
	}
	f.square.network.change(func(n *squareNetwork) { n.customers["customer-a"] = map[string]any{} })
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	got := f.get(t)
	if *got.ConvertedLeadCount != 0 || got.MatchedGrossRevenue.AmountMinor != 0 {
		t.Fatal("cleared customer retained old conversion")
	}
	f.leads = []map[string]any{}
	// A later empty provider page does not erase retained known leads.
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t); *got.VerifiedLeadCount != 1 {
		t.Fatal("retained cohort disappeared")
	}
	if _, err := f.report.Get(context.Background(), f.square.tenant, service.LeadReportQuery{StartDate: "2026-02-30", EndDate: "2026-03-01"}); !errors.Is(err, service.ErrReportingDateRange) {
		t.Fatal("invalid calendar date accepted")
	}
	f.square.clock.Advance(37 * time.Hour)
	if got := f.get(t); got.ConversionAvailability.Status != "stale" {
		t.Fatal("freshness did not age")
	}
}

func TestMetaReportingMissingContactAndPriorCustomer(t *testing.T) {
	f := newReportingFixture(t)
	f.leads = append(f.leads, reportingLead("102", f.leadTime, ""))
	f.payments(t, 1000)
	f.square.network.change(func(n *squareNetwork) {
		p := n.payments[0]
		at := f.leadTime.Add(-24 * time.Hour)
		p["created_at"] = at.Add(-time.Minute).Format(time.RFC3339)
		p["updated_at"] = at
		p["card_details"] = map[string]any{"card_payment_timeline": map[string]any{"captured_at": at.Format(time.RFC3339)}}
	})
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	got := f.get(t)
	if *got.VerifiedLeadCount != 0 || *got.ConvertedLeadCount != 0 || got.ConversionRate != nil || *got.UnverifiedSubmissionCount != 1 {
		data, _ := json.Marshal(got)
		t.Fatalf("prior/missing result %s", data)
	}
}

func TestMetaReportingMatchingRules(t *testing.T) {
	cases := []struct {
		name                                     string
		prepare                                  func(*reportingFixture)
		verified, converted, unverified, revenue int64
		reason                                   string
		mixed                                    bool
	}{
		{name: "same email with conflicting phone", prepare: func(f *reportingFixture) {
			f.leads[0]["field_data"] = []any{map[string]any{"name": "email", "values": []string{"private@example.test"}}, map[string]any{"name": "phone_number", "values": []string{"+15555559999"}}}
		}, unverified: 1, reason: "identity_conflict"},
		{name: "same phone with conflicting email", prepare: func(f *reportingFixture) {
			f.leads[0]["field_data"] = []any{map[string]any{"name": "email", "values": []string{"different@example.test"}}, map[string]any{"name": "phone_number", "values": []string{"+15555550123"}}}
		}, unverified: 1, reason: "identity_conflict"},
		{name: "consistent duplicate customer profiles", prepare: func(f *reportingFixture) {
			f.square.network.change(func(n *squareNetwork) {
				n.customers["customer-b"] = n.customers["customer-a"]
				p := squarePayment("b", "location-a", f.leadTime.Add(48*time.Hour), "customer-b")
				p["created_at"] = f.leadTime.Add(47 * time.Hour)
				p["source_type"] = "CARD"
				n.payments = append(n.payments, p)
			})
		}, verified: 1, converted: 1, revenue: 14000},
		{name: "mixed receipt currency", prepare: func(f *reportingFixture) {
			f.square.network.change(func(n *squareNetwork) {
				n.payments[0]["amount_money"] = map[string]any{"amount": 2000, "currency": "CAD"}
				n.payments[0]["total_money"] = map[string]any{"amount": 2000, "currency": "CAD"}
			})
		}, verified: 1, converted: 1, mixed: true},
		{name: "capture equal to lead", prepare: func(f *reportingFixture) {
			f.square.network.change(func(n *squareNetwork) {
				n.payments[0]["created_at"] = f.leadTime.Add(-time.Minute)
				n.payments[0]["card_details"] = map[string]any{"card_payment_timeline": map[string]any{"captured_at": f.leadTime}}
			})
		}, unverified: 1, reason: "uncertain_timing"},
		{name: "completion interval straddles lead", prepare: func(f *reportingFixture) {
			f.square.network.change(func(n *squareNetwork) { n.payments[0]["created_at"] = f.leadTime.Add(-time.Minute) })
		}, unverified: 1, reason: "uncertain_timing"},
		{name: "exact capture after lead despite earlier creation", prepare: func(f *reportingFixture) {
			f.square.network.change(func(n *squareNetwork) {
				n.payments[0]["created_at"] = f.leadTime.Add(-time.Minute)
				n.payments[0]["card_details"] = map[string]any{"card_payment_timeline": map[string]any{"captured_at": f.leadTime.Add(time.Minute)}}
			})
		}, verified: 1, converted: 1, revenue: 2000},
		{name: "offline timing stays uncertain", prepare: func(f *reportingFixture) {
			f.square.network.change(func(n *squareNetwork) { n.payments[0]["is_offline_payment"] = true })
		}, unverified: 1, reason: "uncertain_timing"},
		{name: "ordinary no match is verified zero", prepare: func(f *reportingFixture) {
			f.square.network.change(func(n *squareNetwork) {
				n.customers["customer-a"] = map[string]any{"email_address": "other@example.test"}
			})
		}, verified: 1},
		{name: "normalization preserves plus tags", prepare: func(f *reportingFixture) {
			f.leads[0] = reportingLead("100", f.leadTime, "private+lead@example.test")
		}, verified: 1},
		{name: "normalization folds email case and whitespace", prepare: func(f *reportingFixture) {
			f.leads[0] = reportingLead("100", f.leadTime, "  PRIVATE@example.test  ")
		}, verified: 1, converted: 1, revenue: 2000},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newReportingFixture(t)
			f.payments(t, 2000)
			tc.prepare(f)
			for attempt := 0; attempt < 2; attempt++ {
				if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
					t.Fatal(err)
				}
				got := f.get(t)
				if *got.VerifiedLeadCount != tc.verified || *got.ConvertedLeadCount != tc.converted || *got.UnverifiedSubmissionCount != tc.unverified || got.UnverifiedSubmissionReasons[tc.reason] != tc.unverified {
					data, _ := json.Marshal(got)
					t.Fatalf("unexpected report: %s", data)
				}
				if tc.mixed {
					if got.MatchedGrossRevenue != nil || got.RevenueAvailability.Reason != "mixed_currency" || got.Spend == nil {
						t.Fatal("mixed currencies were combined")
					}
				} else if got.MatchedGrossRevenue == nil || got.MatchedGrossRevenue.AmountMinor != tc.revenue {
					t.Fatalf("unexpected revenue: %+v", got.MatchedGrossRevenue)
				}
				// Restart readers and remove the payment from subsequent incremental responses.
				f.report = service.NewLeadReportService(store.NewReportingStore(f.square.pool), f.square.clock.Now)
				f.square.network.change(func(n *squareNetwork) { n.payments = nil })
			}
		})
	}
}

func TestMetaReportingRevisesPaymentsWithoutChangingDeliveryFacts(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 12000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	payment := f.square.facts(t, "a")
	expectOutcome(t, payment, "reporting_only", "")
	if payment.AmountMinor != 10000 {
		t.Fatalf("base payment amount changed: %d", payment.AmountMinor)
	}
	f.square.clock.Advance(time.Hour)
	f.square.network.change(func(n *squareNetwork) {
		n.payments[0]["updated_at"] = f.square.clock.Now().Truncate(time.Second)
		n.payments[0]["total_money"] = map[string]any{"amount": 15000, "currency": "USD"}
	})
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t); got.MatchedGrossRevenue.AmountMinor != 15000 || *got.ConvertedLeadCount != 1 {
		t.Fatal("revised receipt was added instead of replaced")
	}
	if err := f.square.service.SyncTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t); got.MatchedGrossRevenue.AmountMinor != 15000 {
		t.Fatal("ordinary sync altered published reporting")
	}
}

func TestMetaReportingCoverageAndLocalDates(t *testing.T) {
	for _, timestamp := range []string{"2026-03-15T06:30:00Z", "2026-11-15T07:30:00Z", "2027-01-01T07:30:00Z"} {
		t.Run(timestamp, func(t *testing.T) {
			at, _ := time.Parse(time.RFC3339, timestamp)
			f := newReportingFixture(t, at)
			loc := mustReportingZone(t)
			// These instants straddle local midnight while sharing a UTC date.
			local := f.leadTime.In(loc)
			midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
			f.leads = []map[string]any{reportingLead("100", midnight.Add(-time.Second), "first@example.test"), reportingLead("101", midnight, "second@example.test")}
			if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
				t.Fatal(err)
			}
			for _, d := range []time.Time{midnight.AddDate(0, 0, -1), midnight} {
				date := d.Format(time.DateOnly)
				got, err := f.report.Get(context.Background(), f.square.tenant, service.LeadReportQuery{StartDate: date, EndDate: date})
				if err != nil {
					t.Fatal(err)
				}
				if got.VerifiedLeadCount == nil || *got.VerifiedLeadCount != 1 || *got.ConvertedLeadCount != 0 {
					t.Fatal("lead assigned to wrong local day")
				}
			}
			got, err := f.report.Get(context.Background(), f.square.tenant, service.LeadReportQuery{})
			if err != nil {
				t.Fatal(err)
			}
			if got.ActualRange == nil || got.ActualRange.StartDate <= got.RequestedRange.StartDate {
				t.Fatal("initial shortened coverage hidden")
			}
			explicit, err := f.report.Get(context.Background(), f.square.tenant, service.LeadReportQuery{StartDate: got.RequestedRange.StartDate, EndDate: got.RequestedRange.EndDate})
			if err != nil {
				t.Fatal(err)
			}
			if explicit.ActualRange != nil || explicit.VerifiedLeadCount != nil {
				t.Fatal("explicit uncovered range silently shortened")
			}
		})
	}
}

func TestMetaReportingCompleteEmptyAndUnavailableSource(t *testing.T) {
	f := newReportingFixture(t)
	f.leads = []map[string]any{}
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	got := f.get(t)
	if got.ConversionRate != nil || *got.VerifiedLeadCount != 0 || *got.UnverifiedSubmissionCount != 0 || got.Spend.AmountMinor != 0 || got.MatchedGrossRevenue.AmountMinor != 0 {
		t.Fatal("complete empty period was not zero")
	}
	f.spend = []map[string]any{{"ad_id": "999999", "date_start": f.leadTime.In(mustReportingZone(t)).Format(time.DateOnly), "date_stop": f.leadTime.In(mustReportingZone(t)).Format(time.DateOnly), "spend": "12.34", "account_currency": "USD"}}
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); !errors.Is(err, service.ErrReportingSourceIncomplete) {
		t.Fatalf("missing ad inventory accepted: %v", err)
	}
	stale := f.get(t)
	if stale.SpendAvailability.Status != "stale" || stale.SpendAvailability.Reason != "source_incomplete" || !stale.AsOf.Equal(*got.AsOf) {
		t.Fatal("incomplete source replaced previous report")
	}
}

func TestMetaReportingSchedulerAndSavedReads(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	original := f.get(t)
	f.fail = true
	if err := f.refresh.RefreshDue(context.Background()); err != nil {
		t.Fatal("fresh tenant should not contact provider")
	}
	f.square.clock.Advance(24 * time.Hour)
	f.failureDelay = 5 * time.Minute
	if err := f.refresh.RefreshDue(context.Background()); err == nil {
		t.Fatal("daily refresh was skipped")
	}
	f.fail = false
	f.square.clock.Advance(55 * time.Minute)
	if err := f.refresh.RefreshDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	current := f.get(t)
	if current.ConversionAvailability.Status != "current" || !current.AsOf.After(*original.AsOf) {
		t.Fatal("failed attempt was not retried")
	}
	f.boundary.server.Close()
	f.square.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			t.Error("saved read contacted Square")
			w.WriteHeader(503)
			return true
		}
	})
	if got := f.get(t); got.MatchedGrossRevenue.AmountMinor != 2000 {
		t.Fatal("saved reads depended on provider")
	}
	if _, err := f.square.status.Get(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
}

func TestMetaReportingCustomerFailureRetainsSavedReport(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	before := f.get(t)
	f.square.network.change(func(n *squareNetwork) { delete(n.customers, "customer-a") })
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err == nil {
		t.Fatal("missing customer accepted as current evidence")
	}
	got := f.get(t)
	if got.ConversionAvailability.Status != "stale" || got.ConversionAvailability.Reason != "source_incomplete" || got.MatchedGrossRevenue.AmountMinor != 2000 || !got.AsOf.Equal(*before.AsOf) {
		t.Fatalf("missing customer changed report: %+v", got.ConversionAvailability)
	}
}

func TestMetaReportingOldCohortMaturesBeyondMetaRetention(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	for i, days := range []int{60, 50} {
		f.square.clock.Advance(time.Duration(days) * 24 * time.Hour)
		attempt, err := f.connection.Authorize(context.Background(), f.square.tenant, "setup")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.connection.Complete(context.Background(), attempt.State, attempt.Binding, "reporting", false); err != nil {
			t.Fatal(err)
		}
		if _, err := f.connection.Select(context.Background(), f.square.tenant, "act_123"); err != nil {
			t.Fatal(err)
		}
		f.square.network.change(func(n *squareNetwork) {
			n.payments = nil
			if i == 1 {
				at := f.square.clock.Now().Add(-time.Hour)
				p := squarePayment("balance", "location-a", at, "customer-a")
				p["created_at"] = at.Add(-time.Minute)
				p["source_type"] = "CARD"
				p["total_money"] = map[string]any{"amount": 5000, "currency": "USD"}
				n.payments = append(n.payments, p)
			}
		})
		if i == 1 {
			f.leads = []map[string]any{}
		}
		if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
			t.Fatal(err)
		}
	}
	got := f.get(t)
	if got.VerifiedLeadCount == nil || *got.VerifiedLeadCount != 1 || *got.ConvertedLeadCount != 1 || got.MatchedGrossRevenue.AmountMinor != 7000 {
		t.Fatal("old cohort failed to mature from later balance")
	}
}

func TestMetaReportingOrganicSubmissionsAreExcluded(t *testing.T) {
	f := newReportingFixture(t)
	f.leads[0]["is_organic"] = true
	delete(f.leads[0], "ad_id")
	delete(f.leads[0], "form_id")
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t); *got.VerifiedLeadCount != 0 || *got.UnverifiedSubmissionCount != 0 {
		t.Fatal("organic/test submission entered paid cohort")
	}
}

func TestMetaReportingTenantsWithIdenticalProviderIDs(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	firstTenant := f.square.tenant
	if err := f.refresh.RefreshTenant(context.Background(), firstTenant); err != nil {
		t.Fatal(err)
	}
	f.square.token = f.square.otherToken
	f.square.tenant = f.square.other
	f.square.connect(t)
	attempt, err := f.connection.Authorize(context.Background(), f.square.tenant, "setup")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.connection.Complete(context.Background(), attempt.State, attempt.Binding, "reporting", false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.connection.Select(context.Background(), f.square.tenant, "act_123"); err != nil {
		t.Fatal(err)
	}
	f.payments(t, 9000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t); got.MatchedGrossRevenue.AmountMinor != 9000 {
		t.Fatal("second tenant reused first tenant's receipt")
	}
	f.square.tenant = firstTenant
	if got := f.get(t); got.MatchedGrossRevenue.AmountMinor != 2000 {
		t.Fatal("second tenant overwrote first tenant's receipt")
	}
}

func TestMetaReportingWithdrawnPaymentRemovesConversion(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	f.square.clock.Advance(time.Hour)
	f.square.network.change(func(n *squareNetwork) {
		p := n.payments[0]
		p["status"] = "CANCELED"
		p["updated_at"] = f.square.clock.Now().Truncate(time.Second)
		delete(p, "amount_money")
		delete(p, "total_money")
	})
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t); *got.VerifiedLeadCount != 1 || *got.ConvertedLeadCount != 0 || got.MatchedGrossRevenue.AmountMinor != 0 {
		t.Fatal("withdrawn payment remained in report")
	}
}
