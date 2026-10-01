package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/square"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

func TestConnectionsPreservesBothProvidersAcrossReconnectAndRestart(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.onBehalfOf = true
	h.rebuild(true)
	h.connect("initial-meta-grant")
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), http.StatusOK)
	selected := h.state().Meta
	me, status, err := requestMe(h.router, h.token)
	if err != nil || status != http.StatusOK {
		t.Fatalf("tenant identity: %d %v", status, err)
	}
	tenant := uuid.MustParse(me.Tenant.ID)
	clock := &squareClock{time: h.clock.now()}
	network := &squareNetwork{clock: clock, merchant: "merchant-a", locations: []string{"location-a"}}
	server := httptest.NewServer(network)
	t.Cleanup(server.Close)
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := square.NewClient(square.Options{ApplicationID: "application", ApplicationSecret: "application-secret",
		Environment: "sandbox", RedirectURI: "https://mithril.test/oauth/square/callback",
		HTTP: &http.Client{Transport: squareTransport{target}}, Now: clock.Now})
	squareService := service.NewSquareService(store.NewSquareStore(h.pool), credentials.NewVault(providerTestKeyring(t)), client, clock.Now)
	connectSquare := func() {
		t.Helper()
		attempt, err := squareService.BeginAuthorization(context.Background(), tenant)
		if err != nil {
			t.Fatal(err)
		}
		if err := squareService.CompleteAuthorization(context.Background(), attempt.State, "square-grant", false); err != nil {
			t.Fatal(err)
		}
	}
	connectSquare()
	startedAt, err := squareService.ActivateTracking(context.Background(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	if err := squareService.SyncTenant(context.Background(), tenant); err != nil {
		t.Fatal(err)
	}
	matchesTime := func(value *string, expected time.Time) bool {
		if value == nil {
			return false
		}
		parsed, err := time.Parse(time.RFC3339Nano, *value)
		return err == nil && parsed.Equal(expected)
	}
	assertConnections := func(syncStatus string) {
		t.Helper()
		state := h.state()
		if state.Square.Status != "connected" || state.Square.MerchantName == nil || *state.Square.MerchantName != "Pineapple" ||
			state.Square.SyncStatus != syncStatus || !matchesTime(state.Square.LastSyncedAt, clock.Now()) {
			t.Fatalf("Square status: %+v", state.Square)
		}
		if state.Tracking.Status != "active" || !matchesTime(state.Tracking.StartedAt, startedAt) {
			t.Fatalf("tracking status: %+v", state.Tracking)
		}
		if state.Meta.Status != "connected" || state.Meta.AdAccount == nil || state.Meta.Dataset == nil ||
			*state.Meta.AdAccount != *selected.AdAccount || *state.Meta.Dataset != *selected.Dataset {
			t.Fatalf("Meta status: %+v", state.Meta)
		}
	}
	assertConnections("current")
	connectSquare()
	assertConnections("current")
	h.connect("replacement-meta-grant")
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), http.StatusOK)
	h.rebuild(true)
	assertConnections("current")
	h.clock.unix.Add(int64((3 * time.Hour).Seconds()))
	assertConnections("stale")
}
