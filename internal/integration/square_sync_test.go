package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/background"
	"github.com/drldavis/mithril/internal/service"
)

func TestSquareSharedWindowPaginationReplayAndNewLocations(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	f.activate(t)
	f.clock.Advance(time.Minute)
	p := squarePayment("a", "location-a", f.clock.Now(), "customer-a")
	q := squarePayment("b", "location-b", f.clock.Now(), "customer-a")
	var fail atomic.Bool
	fail.Store(true)
	f.network.change(func(n *squareNetwork) {
		n.locations = []string{"location-a", "location-b"}
		n.payments = []map[string]any{p, q}
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/v2/payments" {
				return false
			}
			if r.URL.Query().Get("location_id") == "location-b" && fail.Load() {
				w.WriteHeader(503)
				_, _ = io.WriteString(w, `{}`)
				return true
			}
			if r.URL.Query().Get("location_id") == "location-a" {
				switch r.URL.Query().Get("cursor") {
				case "":
					_ = json.NewEncoder(w).Encode(map[string]any{"payments": []any{p}, "cursor": "short"})
				case "short":
					_ = json.NewEncoder(w).Encode(map[string]any{"payments": []any{}, "cursor": "empty"})
				default:
					_ = json.NewEncoder(w).Encode(map[string]any{"payments": []any{p}})
				}
				return true
			}
			return false
		}
	})
	if err := f.service.SyncTenant(context.Background(), f.tenant); err == nil {
		t.Fatal("partial window succeeded")
	}
	expectOutcome(t, f.facts(t, "a"), "eligible", "")
	status, _ := f.status.Get(context.Background(), f.tenant)
	if status.Square.LastSyncedAt != nil || status.Square.SyncStatus != "failed" {
		t.Fatal("partial sync advanced success")
	}
	firstRequests := f.network.seen()
	var lower string
	for _, r := range firstRequests {
		if r.Path != "/v2/payments" {
			continue
		}
		if lower == "" {
			lower = r.Query.Get("updated_at_begin_time")
		}
		if r.Query.Get("updated_at_begin_time") != lower || r.Query.Get("updated_at_end_time") != f.clock.Now().Format(time.RFC3339Nano) || r.Query.Get("begin_time") != "1970-01-01T00:00:00Z" || r.Query.Get("sort_field") != "UPDATED_AT" {
			t.Fatal("inconsistent payment window")
		}
	}
	f.reconstruct()
	fail.Store(false)
	f.sync(t)
	page, err := f.service.ListPayments(context.Background(), f.tenant, service.SquarePaymentQuery{})
	if err != nil || len(page.Payments) != 2 {
		t.Fatalf("replay duplicated payments: %v %+v", err, page)
	}
	checkpoint := f.clock.Now()
	f.clock.Advance(time.Hour)
	before := len(f.network.seen())
	f.network.change(func(n *squareNetwork) { n.override = nil })
	f.sync(t)
	for _, r := range f.network.seen()[before:] {
		if r.Path == "/v2/payments" && r.Query.Get("updated_at_begin_time") != checkpoint.Add(-5*time.Minute).Format(time.RFC3339Nano) {
			t.Fatal("checkpoint not advanced after complete window")
		}
	}
	f.clock.Advance(time.Hour)
	newPayment := squarePayment("new-location-history", "location-c", checkpoint, "customer-a")
	f.network.change(func(n *squareNetwork) {
		n.locations = append(n.locations, "location-c")
		n.payments = append(n.payments, newPayment)
	})
	before = len(f.network.seen())
	f.sync(t)
	for _, r := range f.network.seen()[before:] {
		if r.Path == "/v2/payments" && r.Query.Get("updated_at_begin_time") != lower {
			t.Fatal("new location did not widen all locations")
		}
	}
	expectOutcome(t, f.facts(t, "new-location-history"), "eligible", "")
}

func TestSquareInterruptedDiscoveryRetainsLocationsAndRejectsBadCursors(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	f.sync(t)
	f.clock.Advance(time.Hour)
	f.network.change(func(n *squareNetwork) {
		n.locations = append(n.locations, "vanished")
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/payments" && r.URL.Query().Get("location_id") == "vanished" {
				w.WriteHeader(503)
				_, _ = io.WriteString(w, `{}`)
				return true
			}
			return false
		}
	})
	if err := f.service.SyncTenant(context.Background(), f.tenant); err == nil {
		t.Fatal("failed location accepted")
	}
	f.reconstruct()
	f.network.change(func(n *squareNetwork) { n.locations = []string{"location-a"}; n.override = nil })
	before := len(f.network.seen())
	f.sync(t)
	retained := false
	for _, r := range f.network.seen()[before:] {
		if r.Query.Get("location_id") == "vanished" {
			retained = true
		}
	}
	if !retained {
		t.Fatal("failed discovery lost location")
	}
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/payments" {
				_, _ = io.WriteString(w, `{"cursor":"repeated"}`)
				return true
			}
			return false
		}
	})
	if err := f.service.SyncTenant(context.Background(), f.tenant); err == nil {
		t.Fatal("repeated cursor accepted")
	}
	f.network.change(func(n *squareNetwork) { n.override = nil; n.locations = nil })
	f.sync(t)
}

func TestSquareConcurrentSyncReconnectAndClockLifecycle(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/locations" {
				once.Do(func() {
					close(entered)
					select {
					case <-release:
					case <-r.Context().Done():
					}
				})
			}
			return false
		}
	})
	done := make(chan error, 1)
	go func() { done <- f.service.SyncTenant(context.Background(), f.tenant) }()
	<-entered
	before := len(f.network.seen())
	if err := f.service.SyncTenant(context.Background(), f.tenant); err != nil {
		t.Fatal(err)
	}
	if len(f.network.seen()) != before {
		t.Fatal("concurrent sync entered provider")
	}
	state, cookie := f.begin(t)
	callback := make(chan string, 1)
	go func() {
		r := f.request("GET", "/oauth/square/callback?state="+state+"&code=reconnect", "", "", cookie)
		callback <- r.Header().Get("Location")
	}()
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := <-callback; got != "/connections?provider=square&result=connected" {
		t.Fatalf("reconnect %s", got)
	}
	f.network.change(func(n *squareNetwork) { n.override = nil })
	ticks := make(chan time.Time)
	ctx, cancel := context.WithCancel(context.Background())
	completed := make(chan struct{}, 2)
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/merchants/me" {
				completed <- struct{}{}
			}
			return false
		}
	})
	go func() {
		done <- background.RunSquare(ctx, f.service, slog.New(slog.NewJSONHandler(f.logs, nil)), ticks)
	}()
	select {
	case <-completed:
	case <-time.After(5 * time.Second):
		t.Fatal("no startup synchronization")
	}
	f.clock.Advance(time.Hour)
	ticks <- f.clock.Now()
	select {
	case <-completed:
	case <-time.After(5 * time.Second):
		t.Fatal("no hourly synchronization")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("loop did not stop")
	}
}

func TestSquareLostDatabaseSessionCannotWriteStalePayment(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	f.activate(t)
	f.clock.Advance(time.Minute)
	f.addPayment(squarePayment("session-loss", "location-a", f.clock.Now(), "customer-a"))
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/payments" {
				once.Do(func() {
					close(entered)
					select {
					case <-release:
					case <-r.Context().Done():
					}
				})
			}
			return false
		}
	})
	done := make(chan error, 1)
	go func() { done <- f.service.SyncTenant(context.Background(), f.tenant) }()
	<-entered
	// The disposable PostgreSQL server is a system boundary. Kill its client sessions,
	// then observe recovery only through service reads and subsequent provider requests.
	if _, err := f.pool.Exec(context.Background(), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend'`); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err == nil {
		t.Fatal("lost session reported successful synchronization")
	}
	if _, err := f.service.GetPayment(context.Background(), f.tenant, "session-loss"); err == nil {
		t.Fatal("stale worker wrote through a different session")
	}
	f.network.change(func(n *squareNetwork) { n.override = nil })
	f.reconstruct()
	f.sync(t)
	expectOutcome(t, f.facts(t, "session-loss"), "eligible", "")
}

func TestSquareRunPageLimitAndCancellationAreVisibleFailures(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	var pages atomic.Int32
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/payments" {
				_ = json.NewEncoder(w).Encode(map[string]any{"cursor": fmt.Sprint(pages.Add(1))})
				return true
			}
			return false
		}
	})
	if err := f.service.SyncTenant(context.Background(), f.tenant); err == nil {
		t.Fatal("page limit silently succeeded")
	}
	if pages.Load() != 1000 {
		t.Fatalf("page bound %d", pages.Load())
	}
	status, _ := f.status.Get(context.Background(), f.tenant)
	if status.Square.LastSyncedAt != nil || status.Square.SyncStatus != "failed" {
		t.Fatal("truncated run advanced checkpoint")
	}
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/payments" {
				<-r.Context().Done()
				return true
			}
			return false
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := f.service.SyncTenant(ctx, f.tenant); err == nil {
		t.Fatal("canceled run succeeded")
	}
	f.network.change(func(n *squareNetwork) { n.override = nil })
	f.sync(t)
}

func TestSquareTenantFailureDoesNotStopOtherTenants(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	f.network.change(func(n *squareNetwork) { n.merchant = "merchant-b" })
	firstToken := f.token
	f.token = f.otherToken
	f.connect(t)
	f.token = firstToken
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.Header.Get("Authorization") == "Bearer secret-access-merchant-a" {
				w.WriteHeader(503)
				_, _ = io.WriteString(w, `{}`)
				return true
			}
			return false
		}
	})
	if err := f.service.SyncAll(context.Background()); err == nil {
		t.Fatal("tenant failure not reported")
	}
	status, err := f.status.Get(context.Background(), f.other)
	if err != nil || status.Square.SyncStatus != "current" {
		t.Fatalf("other tenant was skipped %+v %v", status, err)
	}
}

func TestSquareSessionLossDuringRefreshStopsCustomerRechecks(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	f.activate(t)
	f.clock.Advance(time.Second)
	f.addPayment(squarePayment("waiting-on-refresh", "location-a", f.clock.Now(), ""))
	f.sync(t)
	expectOutcome(t, f.facts(t, "waiting-on-refresh"), "waiting_customer", "customer_not_linked")
	f.clock.Advance(time.Hour)
	before := len(f.network.seen())
	var terminated atomic.Bool
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			switch r.URL.Path {
			case "/v2/payments":
				w.WriteHeader(401)
				_, _ = io.WriteString(w, `{"errors":[{"code":"ACCESS_TOKEN_EXPIRED"}]}`)
				return true
			case "/oauth2/token":
				if _, err := f.pool.Exec(context.Background(), `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND backend_type='client backend'`); err != nil {
					t.Error(err)
				} else {
					terminated.Store(true)
				}
			}
			return false
		}
	})
	if err := f.service.SyncTenant(context.Background(), f.tenant); err == nil {
		t.Fatal("lost refresh session reported success")
	}
	if !terminated.Load() {
		t.Fatal("refresh never reached session-loss boundary")
	}
	for _, r := range f.network.seen()[before:] {
		if r.Path == "/v2/payments/waiting-on-refresh" {
			t.Fatal("customer recheck continued after losing the credential/lock session")
		}
	}
	f.network.change(func(n *squareNetwork) { n.override = nil })
	f.reconstruct()
	f.sync(t)
	expectOutcome(t, f.facts(t, "waiting-on-refresh"), "waiting_customer", "customer_not_linked")
}
