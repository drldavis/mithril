package integration_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/background"
	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
)

func TestMetaReportingMissingGrantsAndExpiredCredentials(t *testing.T) {
	for _, complete := range []bool{false, true} {
		name := "first attempt"
		if complete {
			name = "after success"
		}
		t.Run(name, func(t *testing.T) {
			f := newReportingFixture(t)
			f.payments(t, 2000)
			if complete {
				if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
					t.Fatal(err)
				}
			}
			grants := service.NewProviderCredentialService(store.NewProviderConnectionStore(f.square.pool), credentials.NewVault(f.square.keyring))
			var credential map[string]any
			metadata, err := grants.Load(context.Background(), f.square.tenant, service.ProviderMeta, &credential)
			if err != nil {
				t.Fatal(err)
			}
			credential["token_type"] = "USER"
			tokenType := "USER"
			if err := grants.Save(context.Background(), service.SaveProviderCredentials{TenantID: f.square.tenant, Provider: service.ProviderMeta, ExternalAccountID: metadata.ExternalAccountID, MetaTokenType: &tokenType, ExpiresAt: metadata.ExpiresAt, Credential: credential}); err != nil {
				t.Fatal(err)
			}
			if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); !errors.Is(err, service.ErrReportingLeadAccess) {
				t.Fatalf("missing grants: %v", err)
			}
			status, err := f.square.status.Get(context.Background(), f.square.tenant)
			if err != nil {
				t.Fatal(err)
			}
			expected := "failed"
			if complete {
				expected = "stale"
			}
			if status.Meta.ReportingStatus != expected || status.Meta.ReportingReason == nil || *status.Meta.ReportingReason != "lead_access_required" {
				t.Fatalf("unexpected freshness: %+v", status.Meta)
			}
			got := f.get(t)
			if complete {
				if got.MatchedGrossRevenue == nil || got.MatchedGrossRevenue.AmountMinor != 2000 {
					t.Fatal("grant loss erased report")
				}
			} else if got.VerifiedLeadCount != nil {
				t.Fatal("grant loss became zero")
			}
			if complete {
				f.square.clock.Advance(61 * 24 * time.Hour)
				got = f.get(t)
				if got.ConversionAvailability.Status != "stale" || got.ConversionAvailability.Reason != "connection_unavailable" {
					t.Fatal("expiry was not reflected on read")
				}
			}
		})
	}
}

func TestMetaReportingAccountChangeHidesOldResults(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := f.connection.Select(context.Background(), f.square.tenant, "act_124"); err != nil {
		t.Fatal(err)
	}
	got := f.get(t)
	if got.VerifiedLeadCount != nil || got.Spend != nil || got.AsOf != nil {
		t.Fatal("new account inherited old results")
	}
	status, err := f.square.status.Get(context.Background(), f.square.tenant)
	if err != nil {
		t.Fatal(err)
	}
	if status.Meta.LastReportedAt != nil || status.Meta.ReportingStatus != "not_started" {
		t.Fatal("new account inherited old freshness")
	}
}

func TestMetaReportingAtomicPublicationAndGenerationFence(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	old := f.get(t)
	f.square.clock.Advance(time.Hour)
	entered, release := make(chan struct{}), make(chan struct{})
	original := f.square.network.override
	f.square.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/customers/customer-a" {
				close(entered)
				select {
				case <-release:
				case <-r.Context().Done():
					return true
				}
			}
			return original(w, r)
		}
	})
	done := make(chan error, 1)
	go func() { done <- f.refresh.RefreshTenant(context.Background(), f.square.tenant) }()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		close(release)
		t.Fatal("refresh never reached customer boundary")
	}
	observed := f.get(t)
	if !observed.AsOf.Equal(*old.AsOf) || observed.MatchedGrossRevenue.AmountMinor != 2000 {
		close(release)
		t.Fatal("reader saw partial refresh")
	}
	// A real reconnection changes the credential generation during the blocked run.
	attempt, err := f.connection.Authorize(context.Background(), f.square.tenant, "setup")
	if err != nil {
		close(release)
		t.Fatal(err)
	}
	if _, err = f.connection.Complete(context.Background(), attempt.State, attempt.Binding, "reporting", false); err != nil {
		close(release)
		t.Fatal(err)
	}
	close(release)
	if err := <-done; !errors.Is(err, store.ErrReportingScopeChanged) {
		t.Fatalf("old credential generation published: %v", err)
	}
	if got := f.get(t); got.AsOf == nil || !got.AsOf.Equal(*old.AsOf) {
		t.Fatal("reconnection lost previous same-scope snapshot")
	}
}

func TestMetaReportingPublicationFailureRollsBack(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	old := f.get(t)
	f.leads = append(f.leads, reportingLead("101", f.leadTime, "another@example.test"))
	// Inject a database failure at publication; assert only through the report API.
	_, err := f.square.pool.Exec(context.Background(), `CREATE FUNCTION fail_reporting_test() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected publication failure'; END $$; CREATE TRIGGER fail_reporting_test BEFORE INSERT ON meta_lead_cohort_daily_results FOR EACH ROW EXECUTE FUNCTION fail_reporting_test()`)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != service.ErrServiceUnavailable {
		t.Fatalf("publication failure must return a safe service error, got %v", err)
	}
	got := f.get(t)
	if *got.VerifiedLeadCount != 1 || got.MatchedGrossRevenue.AmountMinor != 2000 || !got.AsOf.Equal(*old.AsOf) || got.ConversionAvailability.Status != "stale" {
		t.Fatal("transaction published partial data")
	}
}

func TestMetaReportingUnknownCreativeCannotPublishZero(t *testing.T) {
	f := newReportingFixture(t)
	original := f.boundary.override
	f.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/act_123/ads" {
			writeMetaJSON(w, map[string]any{"data": []any{map[string]any{"id": "456", "account_id": "123", "created_time": f.leadTime, "updated_time": f.leadTime, "creative": map[string]any{"id": "789", "asset_feed_spec": map[string]any{}}}}})
			return true
		}
		return original(w, r)
	})
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); !errors.Is(err, service.ErrReportingSourceIncomplete) {
		t.Fatalf("unknown creative was accepted: %v", err)
	}
	if got := f.get(t); got.VerifiedLeadCount != nil || got.ConversionAvailability.Reason != "source_incomplete" {
		t.Fatal("unknown creative became verified zero")
	}
}

func TestMetaReportingConflictingLeadAcrossAdsFails(t *testing.T) {
	f := newReportingFixture(t)
	original := f.boundary.override
	f.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v25.0/act_123/ads":
			rows := []any{}
			for _, id := range []string{"456", "457"} {
				rows = append(rows, map[string]any{"id": id, "account_id": "123", "created_time": f.leadTime, "updated_time": f.leadTime, "creative": map[string]any{"id": "789", "object_story_spec": map[string]any{"page_id": "321", "link_data": map[string]any{"call_to_action": map[string]any{"value": map[string]any{"lead_gen_form_id": "654"}}}}}})
			}
			writeMetaJSON(w, map[string]any{"data": rows})
			return true
		case "/v25.0/457/leads":
			lead := reportingLead("100", f.leadTime, "different@example.test")
			lead["ad_id"] = "457"
			writeMetaJSON(w, map[string]any{"data": []any{lead}})
			return true
		}
		return original(w, r)
	})
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); !errors.Is(err, service.ErrReportingSourceIncomplete) {
		t.Fatalf("conflicting provider identity was overwritten: %v", err)
	}
}

func TestMetaReportingSquareReconnectDuringMetaReadFencesRun(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	old := f.get(t)
	entered, release := make(chan struct{}), make(chan struct{})
	original := f.boundary.override
	f.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/act_123/ads" {
			close(entered)
			select {
			case <-release:
			case <-r.Context().Done():
				return true
			}
		}
		return original(w, r)
	})
	done := make(chan error, 1)
	go func() { done <- f.refresh.RefreshTenant(context.Background(), f.square.tenant) }()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		close(release)
		t.Fatal("Meta read did not start")
	}
	f.square.connect(t)
	close(release)
	if err := <-done; !errors.Is(err, store.ErrReportingScopeChanged) {
		t.Fatalf("Square reconnect was adopted by old run: %v", err)
	}
	if got := f.get(t); !got.AsOf.Equal(*old.AsOf) {
		t.Fatal("old run published after reconnect")
	}
}

func TestMetaReportingPageBudgetSpansCollections(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	old := f.get(t)
	original := f.boundary.override
	var pages, insights atomic.Int64
	f.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/456/leads" {
			page := pages.Add(1)
			response := map[string]any{"data": []any{}}
			if page < 9999 {
				response["paging"] = map[string]any{"next": f.boundary.server.URL + r.URL.Path + "?after=" + strconv.FormatInt(page, 10)}
			}
			writeMetaJSON(w, response)
			return true
		}
		if r.URL.Path == "/v25.0/act_123/insights" {
			insights.Add(1)
		}
		return original(w, r)
	})
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err == nil {
		t.Fatal("run exceeded aggregate page budget")
	}
	got := f.get(t)
	if got.ConversionAvailability.Reason != "source_incomplete" || !got.AsOf.Equal(*old.AsOf) || got.MatchedGrossRevenue.AmountMinor != 2000 {
		t.Fatal("budget exhaustion damaged saved result")
	}
	if pages.Load() >= 9999 || pages.Load() == 0 || insights.Load() != 0 {
		t.Fatalf("page budget not shared: leads=%d insights=%d", pages.Load(), insights.Load())
	}
}

func TestMetaReportingStartupContinuesAfterTenantFailure(t *testing.T) {
	f := newReportingFixture(t)
	first := f.square.tenant
	f.square.tenant = f.square.other
	f.square.token = f.square.otherToken
	f.square.connect(t)
	attempt, err := f.connection.Authorize(context.Background(), f.square.tenant, "setup")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.connection.Complete(context.Background(), attempt.State, attempt.Binding, "other-reporting", false); err != nil {
		t.Fatal(err)
	}
	if _, err = f.connection.Select(context.Background(), f.square.tenant, "act_123"); err != nil {
		t.Fatal(err)
	}
	f.payments(t, 9000)
	grants := service.NewProviderCredentialService(store.NewProviderConnectionStore(f.square.pool), credentials.NewVault(f.square.keyring))
	var credential map[string]any
	metadata, err := grants.Load(context.Background(), first, service.ProviderMeta, &credential)
	if err != nil {
		t.Fatal(err)
	}
	credential["token_type"] = "USER"
	tokenType := "USER"
	if err := grants.Save(context.Background(), service.SaveProviderCredentials{TenantID: first, Provider: service.ProviderMeta, ExternalAccountID: metadata.ExternalAccountID, MetaTokenType: &tokenType, ExpiresAt: metadata.ExpiresAt, Credential: credential}); err != nil {
		t.Fatal(err)
	}

	ticks := make(chan time.Time)
	close(ticks)
	if err := background.RunMetaReporting(context.Background(), f.refresh, slog.Default(), ticks); err != nil {
		t.Fatal(err)
	}
	if got := f.get(t); got.MatchedGrossRevenue == nil || got.MatchedGrossRevenue.AmountMinor != 9000 {
		t.Fatal("one failed tenant prevented another startup refresh")
	}
	f.square.tenant = first
	if got := f.get(t); got.VerifiedLeadCount != nil || got.ConversionAvailability.Reason != "lead_access_required" {
		t.Fatal("failed first tenant was presented as complete")
	}
}

func TestMetaReportingCancellationRetainsSnapshot(t *testing.T) {
	f := newReportingFixture(t)
	f.payments(t, 2000)
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
		t.Fatal(err)
	}
	old := f.get(t)
	entered := make(chan struct{})
	var requests atomic.Int64
	f.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		requests.Add(1)
		close(entered)
		<-r.Context().Done()
		return true
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- f.refresh.RefreshTenant(ctx, f.square.tenant) }()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("refresh never started")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled refresh succeeded")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled refresh did not stop")
	}
	got := f.get(t)
	if requests.Load() != 1 || !got.AsOf.Equal(*old.AsOf) || got.MatchedGrossRevenue.AmountMinor != 2000 {
		t.Fatal("cancellation continued requests or changed snapshot")
	}
}

func TestMetaReportingEncryptedEvidenceFailureRetainsSnapshot(t *testing.T) {
	for _, target := range []string{"credential", "contact"} {
		t.Run(target, func(t *testing.T) {
			f := newReportingFixture(t)
			f.payments(t, 2000)
			if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != nil {
				t.Fatal(err)
			}
			old := f.get(t)
			f.leads = []map[string]any{}
			// Fault injection at the database boundary, with all assertions through reads.
			query := `UPDATE meta_lead_submissions SET contact_ciphertext='corrupt'::bytea`
			if target == "credential" {
				query = `UPDATE provider_connections SET credentials_ciphertext='corrupt'::bytea WHERE provider='meta'`
			}
			if _, err := f.square.pool.Exec(context.Background(), query); err != nil {
				t.Fatal(err)
			}
			if got := f.get(t); got.MatchedGrossRevenue.AmountMinor != 2000 {
				t.Fatal("read decrypted identity evidence")
			}
			if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err == nil {
				t.Fatal("corrupt evidence published")
			}
			if got := f.get(t); got.ConversionAvailability.Status != "stale" || !got.AsOf.Equal(*old.AsOf) || got.MatchedGrossRevenue.AmountMinor != 2000 {
				t.Fatal("corrupt evidence erased last complete result")
			}
		})
	}
}

func TestMetaReportingUnavailableDatabaseReturnsSafeErrors(t *testing.T) {
	f := newReportingFixture(t)
	f.square.pool.Close()
	if err := f.refresh.RefreshTenant(context.Background(), f.square.tenant); err != service.ErrServiceUnavailable {
		t.Fatalf("refresh exposed an unstable error: %v", err)
	}
	if err := f.refresh.RefreshDue(context.Background()); err != service.ErrServiceUnavailable {
		t.Fatalf("due check exposed an unstable error: %v", err)
	}
}
