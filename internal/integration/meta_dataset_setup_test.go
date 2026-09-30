package integration_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMetaConcurrentSelectionCreatesOneDataset(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	firstCreateStarted := make(chan struct{})
	secondAssetsLoaded := make(chan struct{})
	secondDatasetLookup := make(chan struct{})
	releaseCreate := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(releaseCreate) })
	var accountReads atomic.Int32
	var datasetReads atomic.Int32
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/999/owned_ad_accounts" && accountReads.Add(1) == 2 {
			close(secondAssetsLoaded)
		}
		if r.URL.Path == "/v25.0/999/ads_dataset" && r.Method == http.MethodGet && datasetReads.Add(1) == 2 {
			close(secondDatasetLookup)
		}
		if r.URL.Path == "/v25.0/999/ads_dataset" && r.Method == http.MethodPost {
			select {
			case <-firstCreateStarted:
			default:
				close(firstCreateStarted)
			}
			<-releaseCreate
		}
		return false
	})
	responses := make(chan *httptest.ResponseRecorder, 2)
	go func() { responses <- h.request("PUT", metaBase+"/selection", metaSelectionBody) }()
	select {
	case <-firstCreateStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("first selection did not reach dataset creation")
	}
	go func() { responses <- h.request("PUT", metaBase+"/selection", metaSelectionBody) }()
	select {
	case <-secondAssetsLoaded:
	case <-time.After(5 * time.Second):
		t.Fatal("second selection did not load ad accounts")
	}
	select {
	case <-secondDatasetLookup:
		t.Fatal("second selection looked up the dataset while creation was in progress")
	case <-time.After(100 * time.Millisecond):
	}
	releaseOnce.Do(func() { close(releaseCreate) })
	for range 2 {
		requireMetaStatus(t, <-responses, 200)
	}
	if h.boundary.createCount() != 1 {
		t.Fatalf("created %d datasets", h.boundary.createCount())
	}
	if got := h.state(); got.Meta.Status != "delivery_authorization_required" || got.Meta.Dataset.ID != "888" {
		t.Fatalf("state: %+v", got.Meta)
	}
}

func TestMetaCreatesNamedDatasetAndReusesSavedID(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	assets := h.request("GET", metaBase+"/assets", "")
	requireMetaStatus(t, assets, 200)
	var body map[string]json.RawMessage
	if err := json.Unmarshal(assets.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if _, exists := body["datasets"]; exists {
		t.Fatal("assets exposed datasets for selection")
	}
	selected := h.request("PUT", metaBase+"/selection", metaSelectionBody)
	requireMetaStatus(t, selected, 200)
	requireMetaJSON(t, selected.Body.String(), `{"status":"delivery_authorization_required","ad_account":{"id":"act_123","name":"Pineapple Ads","currency":"USD","timezone":"America/Denver"},"dataset":{"id":"888","name":"Flywheel Purchases"}}`)
	if got := h.state(); got.Meta.Status != "delivery_authorization_required" || got.Meta.Dataset == nil || got.Meta.Dataset.ID != "888" {
		t.Fatalf("state: %+v", got.Meta)
	}
	for range 2 {
		requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	}
	h.connect("user-reconnection")
	if got := h.state(); got.Meta.Status != "delivery_authorization_required" || got.Meta.Dataset == nil || got.Meta.Dataset.ID != "888" {
		t.Fatalf("reconnection: %+v", got.Meta)
	}
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", `{"ad_account_id":"act_124"}`), 200)
	if got := h.state(); got.Meta.AdAccount.ID != "act_124" || got.Meta.Dataset.ID != "888" {
		t.Fatalf("reselection: %+v", got.Meta)
	}
	if h.boundary.createCount() != 1 {
		t.Fatalf("created %d datasets", h.boundary.createCount())
	}
}

func TestMetaReusesSingleExistingDatasetByName(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v25.0/999/ads_dataset" || r.Method != http.MethodGet {
			return false
		}
		writeMetaJSON(w, map[string]any{"data": []any{
			map[string]any{"id": "456", "name": "Pineapple Dataset"},
			map[string]any{"id": "888", "name": "Flywheel Purchases"},
		}})
		return true
	})
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	if got := h.state(); got.Meta.Status != "delivery_authorization_required" || got.Meta.Dataset.ID != "888" {
		t.Fatalf("name match: %+v", got.Meta)
	}
	if h.boundary.createCount() != 0 {
		t.Fatalf("created %d datasets when a name match existed", h.boundary.createCount())
	}
}

func TestMetaStopsWhenMultipleDatasetsShareFlywheelName(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v25.0/999/ads_dataset" || r.Method != http.MethodGet {
			return false
		}
		writeMetaJSON(w, map[string]any{"data": []any{
			map[string]any{"id": "888", "name": "Flywheel Purchases"},
			map[string]any{"id": "889", "name": "Flywheel Purchases"},
		}})
		return true
	})
	requireMetaError(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 503, "provider_unavailable")
	if got := h.state(); got.Meta.Status != "selection_required" || got.Meta.Dataset != nil {
		t.Fatalf("ambiguous dataset: %+v", got.Meta)
	}
	if h.boundary.createCount() != 0 {
		t.Fatalf("created %d datasets despite name matches", h.boundary.createCount())
	}
}

func TestMetaRetryDoesNotCreateAgainWhenCreateResponseIsLost(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	createCalls := 0
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v25.0/999/ads_dataset" || r.Method != http.MethodPost {
			return false
		}
		createCalls++
		h.boundary.mu.Lock()
		h.boundary.datasetCreated = true
		h.boundary.associated = map[string]bool{"act_123": true}
		h.boundary.mu.Unlock()
		connection, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
		} else {
			_ = connection.Close()
		}
		return true
	})
	requireMetaError(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 503, "provider_unavailable")
	if got := h.state(); got.Meta.Status != "selection_required" || got.Meta.Dataset != nil {
		t.Fatalf("uncertain setup: %+v", got.Meta)
	}
	h.boundary.set(nil)
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	if createCalls != 1 {
		t.Fatalf("create called %d times", createCalls)
	}
}

func TestMetaRetryCreatesWhenNoNamedDatasetAppears(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	createCalls := 0
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v25.0/999/ads_dataset" || r.Method != http.MethodPost {
			return false
		}
		createCalls++
		connection, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
		} else {
			_ = connection.Close()
		}
		return true
	})
	requireMetaError(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 503, "provider_unavailable")
	h.boundary.set(nil)
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	if got := h.state(); got.Meta.Status != "delivery_authorization_required" || got.Meta.Dataset.ID != "888" {
		t.Fatalf("retry: %+v", got.Meta)
	}
	if createCalls != 1 || h.boundary.createCount() != 1 {
		t.Fatalf("create attempts: interrupted=%d successful=%d", createCalls, h.boundary.createCount())
	}
}

func TestMetaRetryAfterDefiniteCreateRejection(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	createCalls := 0
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v25.0/999/ads_dataset" || r.Method != http.MethodPost {
			return false
		}
		createCalls++
		w.WriteHeader(http.StatusForbidden)
		writeMetaJSON(w, map[string]any{"error": map[string]any{"code": 200}})
		return true
	})
	for range 2 {
		requireMetaError(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 409, "asset_unavailable")
		if got := h.state(); got.Meta.Status != "selection_required" || got.Meta.Dataset != nil {
			t.Fatalf("rejected setup: %+v", got.Meta)
		}
	}
	if createCalls != 2 {
		t.Fatalf("create called %d times after two definite rejections", createCalls)
	}
	h.boundary.set(nil)
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	if h.boundary.createCount() != 1 {
		t.Fatalf("successful retry created %d datasets", h.boundary.createCount())
	}
}

func TestMetaReconnectionResumesPendingDatasetSetup(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v25.0/888/shared_accounts" || r.Method != http.MethodPost {
			return false
		}
		http.Error(w, "temporary outage", 503)
		return true
	})
	requireMetaError(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 503, "provider_unavailable")
	h.boundary.set(nil)
	h.connect("reconnection")
	if got := h.state(); got.Meta.Status != "selection_required" {
		t.Fatalf("premature connection: %+v", got.Meta)
	}
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	if h.boundary.createCount() != 1 {
		t.Fatalf("created %d datasets", h.boundary.createCount())
	}
}

func TestMetaAssociationFailureKeepsSelectionRequiredUntilRetry(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/999/ads_dataset" && r.Method == http.MethodPost {
			h.boundary.mu.Lock()
			h.boundary.datasetCreated = true
			h.boundary.creates++
			h.boundary.mu.Unlock()
			writeMetaJSON(w, map[string]any{"id": "888"})
			return true
		}
		if r.URL.Path == "/v25.0/888/shared_accounts" {
			http.Error(w, "temporary outage", 503)
			return true
		}
		return false
	})
	requireMetaError(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 503, "provider_unavailable")
	if got := h.state(); got.Meta.Status != "selection_required" {
		t.Fatalf("premature connection: %+v", got.Meta)
	}
	h.boundary.set(nil)
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	if h.boundary.createCount() != 1 {
		t.Fatalf("created %d datasets", h.boundary.createCount())
	}
}
