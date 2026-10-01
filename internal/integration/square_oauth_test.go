package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSquareOAuthHTTPBindingReconnectionAndPrivacy(t *testing.T) {
	f := newSquareFixture(t)
	for _, body := range []string{"null", "[]", `{"tenant_id":"other"}`, "{} {}", ""} {
		if got := f.request("POST", "/api/v1/connections/square/authorize", body, f.token).Code; got != 400 {
			t.Fatalf("invalid body %q: %d", body, got)
		}
	}
	if got := f.request("POST", "/api/v1/connections/square/authorize", "{}", "").Code; got != 401 {
		t.Fatalf("anonymous: %d", got)
	}
	state, cookie := f.begin(t)
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Domain != "" || cookie.MaxAge != 900 {
		t.Fatalf("cookie attributes: %+v", cookie)
	}
	for _, path := range []string{"/oauth/square/callback?state=" + state + "&code=a", "/oauth/square/callback?state=invalid&code=a"} {
		response := f.request("GET", path, "", "")
		if !strings.Contains(response.Header().Get("Location"), "result=failed") {
			t.Fatal("unbound callback accepted")
		}
	}
	response := f.request("GET", "/oauth/square/callback?state="+state+"&code=accepted", "", "", cookie)
	if !strings.Contains(response.Header().Get("Location"), "result=connected") {
		t.Fatal("bound callback failed")
	}
	if response.Header().Get("Referrer-Policy") != "no-referrer" || response.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("callback headers")
	}
	response = f.request("GET", "/oauth/square/callback?state="+state+"&code=accepted", "", "", cookie)
	if !strings.Contains(response.Header().Get("Location"), "result=failed") {
		t.Fatal("replay accepted")
	}
	f.reconstruct()
	status, err := f.status.Get(context.Background(), f.tenant)
	if err != nil || status.Square.Status != "connected" || status.Tracking.Status != "inactive" {
		t.Fatalf("reconstructed status %+v %v", status, err)
	}
	f.activate(t)
	f.clock.Advance(time.Minute)
	f.addPayment(squarePayment("history", "location-a", f.clock.Now(), "customer-a"))
	f.sync(t)
	before := f.facts(t, "history")
	f.network.change(func(n *squareNetwork) { n.merchant = "different" })
	state, cookie = f.begin(t)
	response = f.request("GET", "/oauth/square/callback?state="+state+"&code=different", "", "", cookie)
	if !strings.Contains(response.Header().Get("Location"), "result=failed") {
		t.Fatal("merchant replacement accepted")
	}
	f.network.change(func(n *squareNetwork) { n.merchant = "merchant-a" })
	f.connect(t)
	f.sync(t)
	after := f.facts(t, "history")
	if before.ConnectionID != after.ConnectionID || !before.CompletedAt.Equal(after.CompletedAt) {
		t.Fatal("reconnection changed history")
	}
	response = f.request("GET", "/api/v1/connections", "", f.token)
	if response.Code != 200 {
		t.Fatal(response.Code)
	}
	checkSafe(t, response.Body.String()+f.logs.Text())
	var statusJSON map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &statusJSON); err != nil || len(statusJSON) != 3 {
		t.Fatal("connections response shape")
	}
	other := f.request("GET", "/api/v1/connections", "", f.otherToken)
	if !strings.Contains(other.Body.String(), `"status":"disconnected"`) {
		t.Fatal("connection crossed tenant")
	}
	if _, err := f.service.GetPayment(context.Background(), f.other, "history"); err == nil {
		t.Fatal("cross-tenant payment read")
	}
	if _, err := f.service.PreparePayment(context.Background(), f.other, "history"); err == nil {
		t.Fatal("cross-tenant preparation")
	}
	if _, err := f.service.ActivateTracking(context.Background(), f.other); err == nil {
		t.Fatal("cross-tenant activation")
	}
}

func TestSquareOAuthExpiryDenialConcurrentConsumptionAndFailedInitial(t *testing.T) {
	f := newSquareFixture(t)
	state, cookie := f.begin(t)
	f.clock.Advance(15 * time.Minute)
	response := f.request("GET", "/oauth/square/callback?state="+state+"&code=expired", "", "", cookie)
	if !strings.Contains(response.Header().Get("Location"), "failed") {
		t.Fatal("expired accepted")
	}
	state, cookie = f.begin(t)
	response = f.request("GET", "/oauth/square/callback?state="+state+"&error=provider-secret", "", "", cookie)
	if strings.Contains(response.Header().Get("Location"), "provider-secret") {
		t.Fatal("provider error leaked")
	}
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/oauth2/token" {
				w.WriteHeader(503)
				_, _ = io.WriteString(w, `{"error":"provider-secret"}`)
				return true
			}
			return false
		}
	})
	state, cookie = f.begin(t)
	response = f.request("GET", "/oauth/square/callback?state="+state+"&code=fail", "", "", cookie)
	status, _ := f.status.Get(context.Background(), f.tenant)
	if status.Square.Status != "disconnected" {
		t.Fatal("failed initial connected")
	}
	exchanges := 0
	for _, r := range f.network.seen() {
		if r.Path == "/oauth2/token" {
			exchanges++
		}
	}
	if exchanges != 1 {
		t.Fatalf("uncertain exchange retried %d", exchanges)
	}
	f.network.change(func(n *squareNetwork) { n.override = nil })
	state, cookie = f.begin(t)
	var success atomic.Int32
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			response := f.request("GET", "/oauth/square/callback?state="+state+"&code=once", "", "", cookie)
			if strings.Contains(response.Header().Get("Location"), "result=connected") {
				success.Add(1)
			}
		}()
	}
	wg.Wait()
	if success.Load() != 1 {
		t.Fatal("callback consumed more than once")
	}
	checkSafe(t, f.logs.Text())
}

func TestSquareCredentialRefreshAndReauthorization(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	f.clock.Advance(6 * 24 * time.Hour)
	f.sync(t)
	refreshes := 0
	for _, r := range f.network.seen() {
		if r.Body["grant_type"] == "refresh_token" {
			refreshes++
			if r.Body["scopes"] != "" {
				t.Fatal("refresh reduced scopes")
			}
		}
	}
	if refreshes != 1 {
		t.Fatalf("refresh count %d", refreshes)
	}
	var rejection atomic.Int32
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/v2/locations" && rejection.Add(1) == 1 {
				w.WriteHeader(401)
				_, _ = io.WriteString(w, `{"errors":[{"code":"ACCESS_TOKEN_EXPIRED"}]}`)
				return true
			}
			return false
		}
	})
	f.sync(t)
	f.clock.Advance(6 * 24 * time.Hour)
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/oauth2/token" {
				w.WriteHeader(503)
				_, _ = io.WriteString(w, `{}`)
				return true
			}
			return false
		}
	})
	if err := f.service.SyncTenant(context.Background(), f.tenant); err == nil {
		t.Fatal("refresh outage ignored")
	}
	status, _ := f.status.Get(context.Background(), f.tenant)
	if status.Square.Status != "connected" || status.Square.SyncStatus != "failed" {
		t.Fatalf("outage state %+v", status)
	}
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/oauth2/token" {
				w.WriteHeader(400)
				_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
				return true
			}
			return false
		}
	})
	if err := f.service.SyncTenant(context.Background(), f.tenant); err == nil {
		t.Fatal("revoked grant ignored")
	}
	f.reconstruct()
	status, _ = f.status.Get(context.Background(), f.tenant)
	if status.Square.Status != "needs_reauthorization" {
		t.Fatalf("reauth state %+v", status)
	}
	count := len(f.network.seen())
	if err := f.service.SyncAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.network.seen()) != count {
		t.Fatal("reauth worker called Square")
	}
}

func TestSquareConnectionStatusFreshnessAndDisabledRoutes(t *testing.T) {
	f := newSquareFixture(t)
	response := f.request("GET", "/api/v1/connections", "", f.token)
	var initial map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &initial); err != nil {
		t.Fatal(err)
	}
	squareStatus := initial["square"].(map[string]any)
	if squareStatus["status"] != "disconnected" || squareStatus["merchant_name"] != nil || squareStatus["last_synced_at"] != nil || squareStatus["sync_status"] != "not_started" {
		t.Fatalf("empty status %+v", squareStatus)
	}
	meta := initial["meta"].(map[string]any)
	if meta["ad_account"] != nil || meta["dataset"] != nil || meta["last_reported_at"] != nil || meta["reporting_status"] != "not_started" {
		t.Fatal("Meta fields invented")
	}
	f.connect(t)
	f.network.change(func(n *squareNetwork) { n.locations = nil })
	f.sync(t)
	f.clock.Advance(2 * time.Hour)
	response = f.request("GET", "/api/v1/connections", "", f.token)
	if !strings.Contains(response.Body.String(), `"sync_status":"current"`) {
		t.Fatal("freshness boundary")
	}
	f.clock.Advance(time.Microsecond)
	before := len(f.network.seen())
	response = f.request("GET", "/api/v1/connections", "", f.token)
	if !strings.Contains(response.Body.String(), `"sync_status":"stale"`) || len(f.network.seen()) != before {
		t.Fatal("status uses live Square or wrong freshness")
	}
	f.client = nil
	f.reconstruct()
	f.buildRouter(t)
	response = f.request("POST", "/api/v1/connections/square/authorize", "{}", f.token)
	if response.Code != 503 || !strings.Contains(response.Body.String(), "service_unavailable") {
		t.Fatal("disabled authorization")
	}
	response = f.request("GET", "/oauth/square/callback?state=missing&code=code", "", "")
	if response.Code != 302 || !strings.Contains(response.Header().Get("Location"), "result=failed") {
		t.Fatal("disabled callback fell through to SPA")
	}
	response = f.request("GET", "/api/v1/connections", "", f.token)
	if response.Code != 200 {
		t.Fatal("disabled status unavailable")
	}
}

func TestSquareLatestCookieAndFailedReconnectPreserveExistingConnection(t *testing.T) {
	f := newSquareFixture(t)
	f.connect(t)
	oldState, _ := f.begin(t)
	latestState, latestCookie := f.begin(t)
	response := f.request("GET", "/oauth/square/callback?state="+oldState+"&code=old", "", "", latestCookie)
	if len(response.Result().Cookies()) != 0 {
		t.Fatal("mismatch cleared newer cookie")
	}
	response = f.request("GET", "/oauth/square/callback?state="+latestState+"&code=new", "", "", latestCookie)
	if !strings.Contains(response.Header().Get("Location"), "result=connected") {
		t.Fatal("mismatch consumed newer attempt")
	}
	f.network.change(func(n *squareNetwork) {
		n.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == "/oauth2/token" {
				w.WriteHeader(400)
				_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
				return true
			}
			return false
		}
	})
	state, cookie := f.begin(t)
	response = f.request("GET", "/oauth/square/callback?state="+state+"&code=fail", "", "", cookie)
	if !strings.Contains(response.Header().Get("Location"), "result=failed") {
		t.Fatal("failed reconnect accepted")
	}
	status, _ := f.status.Get(context.Background(), f.tenant)
	if status.Square.Status != "connected" {
		t.Fatal("failed reconnect discarded working connection")
	}
	f.network.change(func(n *squareNetwork) { n.override = nil })
	f.sync(t)
}
