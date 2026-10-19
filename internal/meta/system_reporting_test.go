package meta_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/drldavis/mithril/internal/meta"
)

func TestSystemPageGrantsRequireSystemLeadAccess(t *testing.T) {
	for _, scenario := range []string{"success", "user", "missing permission", "permission denied", "pagination failure"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/debug_token" {
					scopes := []string{"ads_read", "ads_management", "business_management", "leads_retrieval", "pages_show_list", "pages_read_engagement", "pages_manage_ads"}
					tokenType := "SYSTEM_USER"
					if scenario == "user" {
						tokenType = "USER"
					}
					if scenario == "missing permission" {
						scopes = scopes[:3]
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"app_id": "123", "is_valid": true, "type": tokenType, "user_id": "456", "scopes": scopes, "expires_at": 0}})
					return
				}
				calls++
				if r.URL.Path != "/456/accounts" || r.Header.Get("Authorization") != "Bearer system-token" {
					t.Error("incorrect system Page discovery")
				}
				if scenario == "permission denied" || scenario == "pagination failure" && calls == 2 {
					w.WriteHeader(403)
					_, _ = w.Write([]byte(`{"error":{"code":200}}`))
					return
				}
				response := map[string]any{"data": []any{map[string]string{"id": "789", "access_token": "system-page-token"}}}
				if calls == 1 {
					response["paging"] = map[string]any{"cursors": map[string]string{"after": "next"}, "next": "http://" + r.Host + "/456/accounts?after=next"}
				}
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer server.Close()
			client := meta.NewClientWithHTTP(meta.Config{AppID: "123", AppSecret: "secret"}, server.Client().Transport, server.URL)
			pages, err := client.SystemPageGrants(context.Background(), "system-token")
			if scenario == "success" {
				if err != nil || len(pages) != 1 || calls != 2 || pages[0].AccessToken != "system-page-token" {
					t.Fatalf("Page discovery failed: %v", err)
				}
			} else if !errors.Is(err, meta.ErrPermission) || pages != nil {
				t.Fatalf("unavailable system access accepted: %v", err)
			}
			if (scenario == "user" || scenario == "missing permission") && calls != 0 {
				t.Fatal("discovered Pages without system lead permissions")
			}
		})
	}
}
