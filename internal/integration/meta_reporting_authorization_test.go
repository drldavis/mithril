package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/drldavis/mithril/internal/meta"
	"github.com/drldavis/mithril/internal/service"
	"github.com/google/uuid"
)

func TestMetaReportingSystemScopeSurvivesProvisioningAndRestart(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.onBehalfOf = true
	h.rebuild(true)
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v25.0/debug_token":
			if strings.Contains(r.URL.Query().Get("input_token"), "partner") || strings.Contains(r.URL.Query().Get("input_token"), "client-system") {
				data := validMetaInspection()
				data["user_id"] = "654"
				data["scopes"] = []string{"ads_read", "ads_management", "business_management", "leads_retrieval", "pages_show_list", "pages_read_engagement", "pages_manage_ads"}
				writeMetaJSON(w, map[string]any{"data": data})
				return true
			}
			return false
		case "/v25.0/999/owned_pages":
			writeMetaJSON(w, map[string]any{"data": []any{map[string]string{"id": "321"}}})
			return true
		case "/v25.0/999/client_pages":
			writeMetaJSON(w, map[string]any{"data": []any{}})
			return true
		case "/v25.0/654/assigned_pages", "/v25.0/321/assigned_users":
			if r.Method == http.MethodPost {
				writeMetaJSON(w, map[string]bool{"success": true})
			} else {
				writeMetaJSON(w, map[string]any{"data": []any{}})
			}
			return true
		case "/v25.0/654/accounts":
			if r.Header.Get("Authorization") != "Bearer synthetic-client-system-token" {
				t.Error("Page grants not derived from system user")
			}
			writeMetaJSON(w, map[string]any{"data": []any{map[string]string{"id": "321", "access_token": "system-page-token"}}})
			return true
		case "/v25.0/789/accounts":
		default:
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
		ReportingPageIDs []string         `json:"reporting_page_ids"`
		TokenType        string           `json:"token_type"`
		PageGrants       []meta.PageGrant `json:"page_grants"`
	}
	creds := newProviderCredentialService(h.pool, providerTestKeyring(t))
	if _, err := creds.Load(context.Background(), me.Tenant.ID, service.ProviderMeta, &credential); err != nil {
		t.Fatal(err)
	}
	if credential.TokenType != "SYSTEM_USER" || len(credential.PageGrants) != 0 || len(credential.ReportingPageIDs) != 1 || credential.ReportingPageIDs[0] != "321" {
		t.Fatal("provisioning failed to replace personal Page grants with system scope")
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
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 503)
	credential.PageGrants = nil
	credential.ReportingPageIDs = nil
	if _, err := creds.Load(context.Background(), me.Tenant.ID, service.ProviderMeta, &credential); err != nil {
		t.Fatal(err)
	}
	if len(credential.PageGrants) != 0 || len(credential.ReportingPageIDs) != 0 || h.state().Meta.Status != "delivery_authorization_required" {
		t.Fatal("incomplete Page setup claimed readiness or retained old Page grants")
	}
}

func TestMetaOnboardingRetriesWithoutAnotherLogin(t *testing.T) {
	for _, failure := range []string{"assignment", "system Page access", "lead access", "system permissions"} {
		t.Run(failure, func(t *testing.T) {
			h := newMetaHarness(t, migratedPostgres(t))
			h.onBehalfOf = true
			h.rebuild(true)
			var unavailable atomic.Bool
			unavailable.Store(true)
			var exchanges atomic.Int64
			h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path == "/v25.0/oauth/access_token" {
					exchanges.Add(1)
				}
				if r.URL.Path == "/v25.0/321/leadgen_forms" {
					writeMetaJSON(w, map[string]any{"data": []any{map[string]string{"id": "555"}}})
					return true
				}
				if unavailable.Load() {
					if failure == "system permissions" && r.URL.Path == "/v25.0/debug_token" && strings.Contains(r.URL.Query().Get("input_token"), "client-system") {
						data := validMetaInspection()
						data["user_id"] = "654"
						data["scopes"] = []string{"ads_read", "ads_management", "business_management"}
						writeMetaJSON(w, map[string]any{"data": data})
						return true
					}
					if failure == "assignment" && r.URL.Path == "/v25.0/321/assigned_users" ||
						failure == "system Page access" && r.URL.Path == "/v25.0/654/accounts" ||
						failure == "lead access" && r.URL.Path == "/v25.0/555/leads" {
						w.WriteHeader(403)
						writeMetaJSON(w, map[string]any{"error": map[string]int{"code": 200}})
						return true
					}
				}
				if r.URL.Path == "/v25.0/555/leads" {
					writeMetaJSON(w, map[string]any{"data": []any{}})
					return true
				}
				return false
			})
			h.connect("one-login")
			authorizationCalls := exchanges.Load()
			requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 503)
			if h.state().Meta.Status != "delivery_authorization_required" {
				t.Fatal("incomplete reporting setup advertised a connected system credential")
			}
			// Simulate a restart and a repaired/transient provider failure. The
			// original encrypted setup grant must still finish onboarding.
			h.rebuild(true)
			unavailable.Store(false)
			requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
			h.rebuild(true)
			requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
			if h.state().Meta.Status != "connected" || exchanges.Load() != authorizationCalls || h.boundary.createCount() != 1 {
				t.Fatal("retry required another login, duplicated the dataset, or failed to finish setup")
			}
		})
	}
}
