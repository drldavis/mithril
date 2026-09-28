package integration_test

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestMetaCreatesOnlyItsOwnDatasetAndReusesIt(t *testing.T) {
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
	requireMetaJSON(t, selected.Body.String(), `{"status":"connected","ad_account":{"id":"act_123","name":"Pineapple Ads","currency":"USD","timezone":"America/Denver"},"dataset":{"id":"888","name":"Flywheel Purchases"}}`)
	if got := h.state(); got.Meta.Status != "connected" || got.Meta.Dataset == nil || got.Meta.Dataset.ID != "888" {
		t.Fatalf("state: %+v", got.Meta)
	}
	for range 2 {
		requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	}
	h.connect("reconnection")
	if got := h.state(); got.Meta.Status != "connected" || got.Meta.Dataset == nil || got.Meta.Dataset.ID != "888" {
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

func TestMetaRetryRecoversDatasetAfterInterruptedSetup(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v25.0/999/ads_dataset" || r.Method != http.MethodGet {
			return false
		}
		h.boundary.mu.Lock()
		created := h.boundary.datasetCreated
		h.boundary.mu.Unlock()
		if created {
			http.Error(w, "temporary outage", 503)
			return true
		}
		return false
	})
	requireMetaError(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 503, "provider_unavailable")
	if got := h.state(); got.Meta.Status != "selection_required" || got.Meta.Dataset != nil {
		t.Fatalf("partial setup: %+v", got.Meta)
	}
	h.boundary.set(nil)
	h.rebuild(true)
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	if got := h.state(); got.Meta.Status != "connected" || got.Meta.Dataset.ID != "888" {
		t.Fatalf("recovery: %+v", got.Meta)
	}
	if h.boundary.createCount() != 1 {
		t.Fatalf("retry created %d datasets", h.boundary.createCount())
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

func TestMetaReconnectionResumesPendingDatasetSetup(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.connect("initial")
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v25.0/999/ads_dataset" || r.Method != http.MethodGet {
			return false
		}
		h.boundary.mu.Lock()
		created := h.boundary.datasetCreated
		h.boundary.mu.Unlock()
		if created {
			http.Error(w, "temporary outage", 503)
			return true
		}
		return false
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
