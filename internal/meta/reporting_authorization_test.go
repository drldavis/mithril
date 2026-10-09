package meta_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/drldavis/mithril/internal/meta"
)

func TestReportingPageProvisioningIsScopedAndIdempotent(t *testing.T) {
	for _, scenario := range []string{"success", "profile page", "permission denied", "missing system page", "partial business pages", "lead access denied", "assignment read failure"} {
		t.Run(scenario, func(t *testing.T) {
			assigned := false
			writes := 0
			scopes := []string{"ads_read", "ads_management", "business_management", "leads_retrieval", "pages_show_list", "pages_read_engagement", "pages_manage_ads"}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				respond := func(body any) { _ = json.NewEncoder(w).Encode(body) }
				switch r.URL.Path {
				case "/999/owned_pages":
					if r.URL.Query().Get("after") == "next" {
						if scenario == "partial business pages" {
							w.WriteHeader(503)
							respond(map[string]any{"error": map[string]int{"code": 2}})
							return
						}
						respond(map[string]any{"data": []any{map[string]string{"id": "321"}}})
						return
					}
					respond(map[string]any{"data": []any{}, "paging": map[string]string{"next": "http://" + r.Host + "/999/owned_pages?after=next"}})
				case "/999/client_pages":
					respond(map[string]any{"data": []any{}})
				case "/654/assigned_pages":
					{
						if scenario == "assignment read failure" {
							w.WriteHeader(503)
							respond(map[string]any{"error": map[string]int{"code": 2}})
							return
						}
						if r.Header.Get("Authorization") != "Bearer system-token" {
							t.Error("Page assignment inspection used incorrect grant")
						}
						tasks := []string{"MESSAGING"}
						if assigned {
							tasks = append(tasks, "ADVERTISE", "ANALYZE", "MANAGE_LEADS")
						}
						if scenario == "profile page" {
							for i, task := range tasks {
								tasks[i] = "PROFILE_PLUS_" + task
							}
						}
						respond(map[string]any{"data": []any{map[string]any{"id": "321", "tasks": tasks}}})
						return
					}
				case "/321/assigned_users":
					if r.Method != http.MethodPost {
						t.Fatal("Page assignment inspection must not require extra user permissions")
					}
					writes++
					_ = r.ParseForm()
					expected := []string{"ADVERTISE", "ANALYZE", "MANAGE_LEADS", "MESSAGING"}
					if scenario == "profile page" {
						for i, task := range expected {
							expected[i] = "PROFILE_PLUS_" + task
						}
					}
					var tasks []string
					if json.Unmarshal([]byte(r.Form.Get("tasks")), &tasks) != nil || !reflect.DeepEqual(tasks, expected) || r.Form.Get("user") != "654" || r.Header.Get("Authorization") != "Bearer user-token" {
						t.Error("assignment failed to preserve tasks or use bootstrap user")
					}
					if scenario == "permission denied" {
						w.WriteHeader(403)
						respond(map[string]any{"error": map[string]int{"code": 200}})
						return
					}
					assigned = true
					respond(map[string]bool{"success": true})
				case "/321/leadgen_forms":
					if r.Header.Get("Authorization") != "Bearer system-page" {
						t.Error("personal token used for form verification")
					}
					respond(map[string]any{"data": []any{map[string]string{"id": "555"}}})
				case "/555/leads":
					if r.Header.Get("Authorization") != "Bearer system-page" || r.URL.Query().Get("fields") != "id" {
						t.Error("incorrect lead verification")
					}
					if scenario == "lead access denied" {
						w.WriteHeader(403)
						respond(map[string]any{"error": map[string]int{"code": 200}})
						return
					}
					respond(map[string]any{"data": []any{}})
				case "/debug_token":
					respond(map[string]any{"data": map[string]any{"app_id": "123", "is_valid": true, "type": "SYSTEM_USER", "user_id": "654", "expires_at": 0, "scopes": scopes}})
				case "/654/accounts":
					if r.Header.Get("Authorization") != "Bearer system-token" {
						t.Error("personal token used for worker Page discovery")
					}
					rows := []any{map[string]string{"id": "321", "access_token": "system-page"}}
					if scenario == "missing system page" {
						rows = []any{}
					}
					respond(map[string]any{"data": rows})
				default:
					t.Errorf("unexpected asset access %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer server.Close()
			client := meta.NewClientWithHTTP(meta.Config{AppID: "123", AppSecret: "secret"}, server.Client().Transport, server.URL)
			authorized := []meta.PageGrant{{PageID: "321", AccessToken: "user-page"}, {PageID: "777", AccessToken: "another-business-page"}}
			run := func() ([]string, error) {
				return client.ProvisionReportingPages(context.Background(), "user-token", "999", "system-token", meta.Inspection{Subject: "654", Type: "SYSTEM_USER", Scopes: scopes}, authorized)
			}
			pages, err := run()
			if scenario != "success" && scenario != "profile page" {
				if err == nil || pages != nil {
					t.Fatal("partial authorization accepted")
				}
				return
			}
			if err != nil || !reflect.DeepEqual(pages, []string{"321"}) {
				t.Fatalf("scope %v error %v", pages, err)
			}
			if _, err = run(); err != nil || writes != 1 {
				t.Fatalf("repeat provision duplicated assignment: writes=%d error=%v", writes, err)
			}
		})
	}
}

func TestReportingPermissionDenialPreservesBaseSystemProvisioning(t *testing.T) {
	attempts := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		respond := func(body any) { _ = json.NewEncoder(w).Encode(body) }
		switch r.URL.Path {
		case "/debug_token":
			scopes := []string{"business_management", "ads_management", "ads_read"}
			if r.URL.Query().Get("input_token") == "partner-token" {
				scopes = append(scopes, "leads_retrieval", "pages_show_list", "pages_read_engagement", "pages_manage_ads")
			}
			respond(map[string]any{"data": map[string]any{"app_id": "123", "is_valid": true, "type": "SYSTEM_USER", "user_id": "654", "expires_at": 0, "scopes": scopes}})
		case "/999/access_token":
			_ = r.ParseForm()
			scope := r.Form.Get("scope")
			attempts = append(attempts, scope)
			if strings.Contains(scope, "leads_retrieval") {
				w.WriteHeader(403)
				respond(map[string]any{"error": map[string]int{"code": 200}})
				return
			}
			respond(map[string]string{"access_token": "client-token"})
		case "/me":
			respond(map[string]string{"id": "654"})
		case "/act_123/assigned_users":
			respond(map[string]any{"data": []any{map[string]any{"id": "654", "tasks": []string{"ADVERTISE", "ANALYZE"}}}})
		case "/888":
			respond(map[string]string{"id": "888", "name": meta.FlywheelDatasetName})
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	client := meta.NewClientWithHTTP(meta.Config{AppID: "123", AppSecret: "secret", PartnerBusinessID: "456", PartnerSystemUserToken: "partner-token"}, server.Client().Transport, server.URL)
	token, inspection, err := client.ProvisionSystemUser(context.Background(), "user-token", "999", "act_123", "888")
	if err != nil || token.AccessToken != "client-token" || inspection.CanReadLeads() || len(attempts) != 2 || attempts[1] != "business_management,ads_management,ads_read" {
		t.Fatalf("base connection not preserved: err=%v attempts=%v", err, attempts)
	}
}
