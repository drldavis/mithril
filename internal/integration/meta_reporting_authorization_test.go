package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/drldavis/mithril/internal/meta"
	"github.com/drldavis/mithril/internal/service"
	"github.com/google/uuid"
)

func TestMetaReportingGrantsSurviveProvisioningAndRestart(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.onBehalfOf = true
	h.rebuild(true)
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v25.0/789/accounts" {
			return false
		}
		writeMetaJSON(w, map[string]any{"data": []any{map[string]string{"id": "321", "access_token": "private-reporting-page-token"}}})
		return true
	})
	h.connect("reporting")
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	h.rebuild(true)
	var me struct {
		Tenant struct {
			ID uuid.UUID `json:"id"`
		} `json:"tenant"`
	}
	if err := json.Unmarshal(h.request("GET", "/api/v1/me", "").Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}
	var credential struct {
		TokenType  string           `json:"token_type"`
		PageGrants []meta.PageGrant `json:"page_grants"`
	}
	creds := newProviderCredentialService(h.pool, providerTestKeyring(t))
	if _, err := creds.Load(context.Background(), me.Tenant.ID, service.ProviderMeta, &credential); err != nil {
		t.Fatal(err)
	}
	if credential.TokenType != "SYSTEM_USER" || len(credential.PageGrants) != 1 || credential.PageGrants[0].AccessToken != "private-reporting-page-token" {
		t.Fatal("provisioning lost Page grant")
	}
	response := h.request("GET", "/api/v1/connections", "")
	if strings.Contains(response.Body.String(), "private-reporting-page-token") || strings.Contains(h.logs.text(), "private-reporting-page-token") {
		t.Fatal("Page token exposed")
	}
	// A new authorization replaces the old Page scope rather than retaining a
	// grant absent from the new user's authorized Pages.
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/v25.0/789/accounts" {
			return false
		}
		w.WriteHeader(403)
		writeMetaJSON(w, map[string]any{"error": map[string]int{"code": 200}})
		return true
	})
	h.connect("without-page-access")
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	credential.PageGrants = nil
	if _, err := creds.Load(context.Background(), me.Tenant.ID, service.ProviderMeta, &credential); err != nil {
		t.Fatal(err)
	}
	if len(credential.PageGrants) != 0 || h.state().Meta.Status != "connected" {
		t.Fatal("missing lead grants broke setup or retained old Page grants")
	}
}
