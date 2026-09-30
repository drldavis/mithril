package integration_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestMetaOnBehalfOfConnectAndReconnectThroughHTTP(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.onBehalfOf = true
	h.rebuild(true)
	h.connect("first-user-grant")
	if got := h.state().Meta.Status; got != "selection_required" {
		t.Fatalf("after grant: %s", got)
	}
	selected := h.request("PUT", metaBase+"/selection", metaSelectionBody)
	requireMetaStatus(t, selected, 200)
	requireMetaJSON(t, selected.Body.String(), `{"status":"connected","ad_account":{"id":"act_123","name":"Pineapple Ads","currency":"USD","timezone":"America/Denver"},"dataset":{"id":"888","name":"Flywheel Purchases"}}`)
	if got := h.state().Meta; got.Status != "connected" || got.Dataset.ID != "888" {
		t.Fatalf("after provisioning: %+v", got)
	}
	h.boundary.mu.Lock()
	managedRequests := 0
	for _, path := range h.boundary.calls {
		if path == "/v25.0/9876/managed_businesses" {
			managedRequests++
		}
	}
	h.boundary.mu.Unlock()
	if managedRequests != 1 {
		t.Fatalf("on-behalf-of relationship requests = %d, want 1", managedRequests)
	}
	h.connect("reconnect-user-grant")
	if got := h.state().Meta.Status; got != "delivery_authorization_required" {
		t.Fatalf("after user reconnection: %s", got)
	}
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	if got := h.state().Meta.Status; got != "connected" {
		t.Fatalf("after reprovisioning: %s", got)
	}
	if h.boundary.createCount() != 1 {
		t.Fatalf("created %d datasets", h.boundary.createCount())
	}
}

func TestMetaReconnectClearsUnavailableSavedAccount(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.onBehalfOf = true
	h.rebuild(true)
	h.connect("first-user-grant")
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/999/access_token" {
			w.WriteHeader(http.StatusServiceUnavailable)
			writeMetaJSON(w, map[string]any{"error": map[string]any{"code": 4}})
			return true
		}
		return false
	})
	requireMetaError(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 503, "provider_unavailable")
	if got := h.state().Meta.Status; got != "delivery_authorization_required" {
		t.Fatalf("partial setup status = %s", got)
	}
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/999/owned_ad_accounts" {
			writeMetaJSON(w, map[string]any{"data": []any{map[string]any{
				"id": "act_124", "name": "Other Ads", "currency": "CAD", "timezone_name": "America/Toronto",
			}}})
			return true
		}
		return false
	})
	h.connect("replacement-user-grant")
	if got := h.state().Meta; got.Status != "selection_required" || got.AdAccount != nil || got.Dataset != nil {
		t.Fatalf("reconnection state = %+v", got)
	}
	response := h.request("GET", metaBase+"/assets", "")
	requireMetaStatus(t, response, 200)
	requireMetaJSON(t, response.Body.String(), `{"ad_accounts":[{"id":"act_124","name":"Other Ads","currency":"CAD","timezone":"America/Toronto"}]}`)
	if h.boundary.createCount() != 1 {
		t.Fatalf("reconnection created %d datasets", h.boundary.createCount())
	}
}

func TestMetaOnBehalfOfExpiredMintCannotCommitAfterDatabaseWait(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.onBehalfOf = true
	h.rebuild(true)
	h.connect("user-grant")
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/999/access_token" {
			w.WriteHeader(http.StatusServiceUnavailable)
			writeMetaJSON(w, map[string]any{"error": map[string]any{"code": 4}})
			return true
		}
		return false
	})
	requireMetaError(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 503, "provider_unavailable")
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/debug_token" && strings.Contains(r.URL.Query().Get("input_token"), "client-system") {
			inspection := validMetaInspection()
			inspection["user_id"] = "654"
			inspection["expires_at"] = h.clock.unix.Load() + 60
			writeMetaJSON(w, map[string]any{"data": inspection})
			return true
		}
		return false
	})
	await, release := blockMetaWrites(t, h.pool)
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- h.request("PUT", metaBase+"/selection", metaSelectionBody) }()
	await()
	h.clock.unix.Add(60)
	release()
	requireMetaError(t, <-result, 409, "connection_not_ready")
	if got := h.state().Meta; got.Status != "delivery_authorization_required" || got.Dataset.ID != "888" {
		t.Fatalf("expired mint changed connection: %+v", got)
	}
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	if h.boundary.createCount() != 1 {
		t.Fatalf("created %d datasets", h.boundary.createCount())
	}
}

func TestMetaOnBehalfOfFailureRetainsDatasetForRetry(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.onBehalfOf = true
	h.rebuild(true)
	h.connect("user-grant")
	failOnce := true
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/act_123/assigned_users" && r.Method == http.MethodPost && failOnce {
			failOnce = false
			w.WriteHeader(http.StatusForbidden)
			writeMetaJSON(w, map[string]any{"error": map[string]any{"code": 200}})
			return true
		}
		return false
	})
	requireMetaError(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 503, "provider_unavailable")
	if got := h.state().Meta; got.Status != "delivery_authorization_required" || got.Dataset.ID != "888" {
		t.Fatalf("partial setup: %+v", got)
	}
	h.boundary.mu.Lock()
	h.boundary.associated["act_123"] = false
	h.boundary.mu.Unlock()
	h.boundary.set(nil)
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	if got := h.state().Meta.Status; got != "connected" {
		t.Fatalf("after retry: %s", got)
	}
	if h.boundary.createCount() != 1 {
		t.Fatalf("created %d datasets", h.boundary.createCount())
	}
}

func TestMetaConcurrentFirstSelectionsCannotMixBusinesses(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("user-grant")
	entered, release := make(chan struct{}), make(chan struct{})
	var blockOnce atomic.Bool
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v25.0/me/businesses":
			writeMetaJSON(w, map[string]any{"data": []any{map[string]any{"id": "999"}, map[string]any{"id": "998"}}})
			return true
		case "/v25.0/998/owned_ad_accounts":
			if blockOnce.CompareAndSwap(false, true) {
				close(entered)
				<-release
			}
			writeMetaJSON(w, map[string]any{"data": []any{map[string]any{"id": "act_998", "name": "Other Business Ads", "currency": "USD", "timezone_name": "America/Denver"}}})
			return true
		}
		return false
	})
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- h.request("PUT", metaBase+"/selection", `{"ad_account_id":"act_998"}`) }()
	awaitMetaBoundary(t, entered)
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	releaseOnce.Do(func() { close(release) })
	requireMetaError(t, <-result, 409, "asset_unavailable")
	if got := h.state().Meta; got.AdAccount == nil || got.AdAccount.ID != "act_123" || got.Dataset.ID != "888" {
		t.Fatalf("concurrent selection crossed businesses: %+v", got)
	}
}

func TestMetaSavedSelectionChecksReconnectAfterNetworkWait(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.onBehalfOf = true
	h.rebuild(true)
	h.connect("initial-user-grant")
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	entered, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/act_123/adspixels" && r.Header.Get("Authorization") == "Bearer synthetic-client-system-token" {
			close(entered)
			<-release
		}
		return false
	})
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- h.request("PUT", metaBase+"/selection", metaSelectionBody) }()
	awaitMetaBoundary(t, entered)
	h.connect("replacement-user-grant")
	releaseOnce.Do(func() { close(release) })
	requireMetaError(t, <-result, 409, "connection_not_ready")
	if got := h.state().Meta.Status; got != "delivery_authorization_required" {
		t.Fatalf("replacement connection status = %s", got)
	}
}
