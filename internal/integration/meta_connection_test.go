package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/app"
	"github.com/drldavis/mithril/internal/config"
)

func TestMetaConnectionLifecycleThroughHTTP(t *testing.T) {
	pool := migratedPostgres(t)
	h := newMetaHarness(t, pool)
	requireMetaJSON(t, h.request("GET", "/api/v1/connections", "").Body.String(), `{
        "square":{"status":"disconnected","merchant_name":null,"last_synced_at":null,"sync_status":"not_started"},
        "meta":{"status":"disconnected","ad_account":null,"dataset":null,"last_reported_at":null,"reporting_status":"not_started","reporting_reason":null},
        "tracking":{"status":"inactive","started_at":null}}`)
	initial := h.state()
	if initial.Meta.Status != "disconnected" || initial.Meta.AdAccount != nil || initial.Meta.Dataset != nil ||
		initial.Square.Status != "disconnected" || initial.Square.SyncStatus != "not_started" ||
		initial.Tracking.Status != "inactive" || initial.Tracking.StartedAt != nil || initial.Meta.ReportingStatus != "not_started" ||
		initial.Meta.LastReportedAt != nil || initial.Square.MerchantName != nil || initial.Square.LastSyncedAt != nil {
		t.Fatalf("initial state: %+v", initial)
	}
	requireMetaError(t, h.request("GET", metaBase+"/assets", ""), 409, "connection_not_ready")
	attempt := h.authorize()
	if h.state().Meta.Status != "disconnected" {
		t.Fatal("initiation connected tenant")
	}
	query := attempt.url.Query()
	if attempt.url.Host != "www.facebook.com" || attempt.url.Path != "/v25.0/dialog/oauth" ||
		query.Get("client_id") != "1234" || query.Get("config_id") != "5678" || query.Get("response_type") != "code" ||
		query.Get("redirect_uri") != "https://mithril.test/oauth/meta/callback" || len(query) != 5 {
		t.Fatalf("authorization URL %s", attempt.url)
	}
	cookie := attempt.cookie
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Domain != "" ||
		cookie.Path != "/oauth/meta/callback" || cookie.MaxAge != 600 || cookie.Value == attempt.state {
		t.Fatalf("cookie flags: %v", cookie)
	}
	h.rebuild(true)
	requireMetaRedirect(t, h.callback(attempt, "first"), true)
	requireMetaRedirect(t, h.callback(attempt, "first"), false)
	if h.state().Meta.Status != "selection_required" {
		t.Fatal("missing selection_required")
	}
	h.rebuild(true)
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/v25.0/debug_token" {
			if r.URL.Query().Get("input_token") != "synthetic-token-extended-first" {
				t.Error("restart lost issued token")
			}
		} else if r.Header.Get("Authorization") != "Bearer synthetic-token-extended-first" {
			t.Error("restart used wrong token")
		}
		return false
	})
	response := h.request("GET", metaBase+"/assets", "")
	h.boundary.set(nil)
	requireMetaStatus(t, response, 200)
	var assets assetsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &assets); err != nil {
		t.Fatal(err)
	}
	if len(assets.AdAccounts) != 2 || assets.AdAccounts[0].ID != "act_123" || assets.AdAccounts[0].Timezone != "America/Denver" ||
		len(assets.Datasets) != 0 {
		t.Fatalf("assets: %+v", assets)
	}
	for range 2 {
		response := h.request("PUT", metaBase+"/selection", metaSelectionBody)
		requireMetaStatus(t, response, 200)
		requireMetaJSON(t, response.Body.String(), `{"status":"delivery_authorization_required","ad_account":{"id":"act_123","name":"Pineapple Ads","currency":"USD","timezone":"America/Denver"},"dataset":{"id":"888","name":"Flywheel Purchases"}}`)
	}
	selected := h.state()
	if selected.Meta.Status != "delivery_authorization_required" || selected.Meta.AdAccount.Name != "Pineapple Ads" || selected.Meta.Dataset.ID != "888" {
		t.Fatalf("selection: %+v", selected.Meta)
	}
	for _, body := range []string{`{"ad_account_id":"act_999"}`} {
		requireMetaError(t, h.request("PUT", metaBase+"/selection", body), 409, "asset_unavailable")
	}
	if got := h.state(); *got.Meta.AdAccount != *selected.Meta.AdAccount || *got.Meta.Dataset != *selected.Meta.Dataset {
		t.Fatal("failed selection replaced assets")
	}
	other := h.requestWithToken("GET", "/api/v1/connections", "", h.otherToken)
	var otherState connectionsResponse
	if err := json.Unmarshal(other.Body.Bytes(), &otherState); err != nil || otherState.Meta.Status != "disconnected" {
		t.Fatalf("cross-tenant state: %s", other.Body)
	}
	requireMetaError(t, h.requestWithToken("GET", metaBase+"/assets", "", h.otherToken), 409, "connection_not_ready")
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", `{"ad_account_id":"act_124"}`), 200)
	h.rebuild(true)
	if h.state().Meta.AdAccount.ID != "act_124" {
		t.Fatal("changed selection not durable")
	}
	reconnect := h.authorize()
	if h.state().Meta.Status != "delivery_authorization_required" {
		t.Fatal("initiation damaged connection")
	}
	requireMetaRedirect(t, h.requestWithToken("GET", "/oauth/meta/callback?state="+reconnect.state+"&error=access_denied", "", "", reconnect.cookie), false)
	if h.state().Meta.AdAccount.ID != "act_124" {
		t.Fatal("failed reconnect changed pair")
	}
	h.connect("user-replacement")
	if got := h.state(); got.Meta.Status != "delivery_authorization_required" || got.Meta.AdAccount == nil || got.Meta.Dataset == nil {
		t.Fatalf("reconnect state: %+v", got.Meta)
	}
	for _, secret := range []string{"synthetic-meta-secret", "synthetic-token-extended-first", "synthetic-token-user-replacement", attempt.state, attempt.cookie.Value} {
		if strings.Contains(h.logs.text(), secret) || strings.Contains(response.Body.String(), secret) {
			t.Fatal("sensitive value leaked")
		}
	}
}

func TestMetaUserTokenSetsUpDatasetThroughHTTP(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/v25.0/oauth/access_token":
			if r.URL.Query().Get("grant_type") == "fb_exchange_token" {
				_ = r.ParseForm()
				if r.Form.Get("grant_type") != "fb_exchange_token" || !strings.HasPrefix(r.Form.Get("fb_exchange_token"), "synthetic-token-user") {
					t.Error("incorrect long-lived user token exchange")
				}
				writeMetaJSON(w, map[string]any{"access_token": "synthetic-long-user-token", "expires_in": 5184000})
				return true
			}
		case "/v25.0/debug_token":
			data := validMetaInspection()
			data["type"] = "USER"
			writeMetaJSON(w, map[string]any{"data": data})
			return true
		case "/v25.0/me":
			if r.URL.Query().Get("fields") != "id" {
				t.Error("user token requested system-user-only business field")
			}
			writeMetaJSON(w, map[string]any{"id": "789"})
			return true
		case "/v25.0/me/businesses":
			writeMetaJSON(w, map[string]any{"data": []any{
				map[string]any{"id": "111"}, map[string]any{"id": "999"}, map[string]any{"id": "222"},
			}})
			return true
		case "/v25.0/111/owned_ad_accounts", "/v25.0/222/owned_ad_accounts":
			writeMetaJSON(w, map[string]any{"data": []any{}})
			return true
		case "/v25.0/999/owned_ad_accounts":
			if r.Header.Get("Authorization") != "Bearer synthetic-long-user-token" {
				t.Error("setup did not use stored long-lived user token")
			}
		}
		return false
	})
	requireMetaRedirect(t, h.callback(h.authorize(), "user"), true)
	if h.state().Meta.Status != "selection_required" {
		t.Fatal("user login did not advance to selection")
	}
	h.rebuild(true)
	requireMetaStatus(t, h.request("GET", metaBase+"/assets", ""), 200)
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	state := h.state()
	if state.Meta.Status != "delivery_authorization_required" || state.Meta.Dataset == nil || state.Meta.Dataset.ID != "888" || h.boundary.createCount() != 1 {
		t.Fatalf("user-token setup: %+v, dataset creates = %d", state.Meta, h.boundary.createCount())
	}
	requireMetaRedirect(t, h.callback(h.authorize(), "user-again"), true)
	if h.state().Meta.Status != "delivery_authorization_required" {
		t.Fatal("reconnection lost saved dataset selection")
	}
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	if h.state().Meta.Dataset.ID != "888" || h.boundary.createCount() != 1 {
		t.Fatal("user reconnection created another dataset")
	}
}

func TestMetaCallbackFailuresAndInputValidation(t *testing.T) {
	pool := migratedPostgres(t)
	h := newMetaHarness(t, pool)
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/api/v1/connections", ""}, {"POST", metaBase + "/authorize", "{}"}, {"GET", metaBase + "/assets", ""}, {"PUT", metaBase + "/selection", metaSelectionBody},
	} {
		for _, token := range []string{"", "invalid"} {
			requireMetaError(t, h.requestWithToken(route.method, route.path, route.body, token), 401, "unauthenticated")
		}
	}
	if h.boundary.count() != 0 {
		t.Fatal("unauthenticated request reached Meta")
	}
	for _, body := range []string{"", "null", "[]", `{"tenant_id":"injected"}`, "{} {}", "{", strings.Repeat(" ", 4100) + "{}"} {
		requireMetaError(t, h.request("POST", metaBase+"/authorize", body), 400, "invalid_request")
	}
	for _, body := range []string{"null", "{}", `{"ad_account_id":null}`, `{"ad_account_id":123}`,
		`{"ad_account_id":"123"}`, `{"ad_account_id":"act_123","dataset_id":"x"}`, metaSelectionBody + "{}", `{"ad_account_id":"act_123","tenant_id":"x"}`} {
		requireMetaError(t, h.request("PUT", metaBase+"/selection", body), 400, "invalid_request")
	}
	for _, scenario := range []string{"missing cookie", "wrong cookie", "wrong state", "missing code", "denied", "duplicate state", "duplicate code", "code and error", "expired"} {
		t.Run(scenario, func(t *testing.T) {
			attempt := h.authorize()
			path := "/oauth/meta/callback?state=" + attempt.state + "&code=private-code"
			cookies := []*http.Cookie{attempt.cookie}
			switch scenario {
			case "missing cookie":
				cookies = nil
			case "wrong cookie":
				copy := *attempt.cookie
				copy.Value = "wrong"
				cookies = []*http.Cookie{&copy}
			case "wrong state":
				path = "/oauth/meta/callback?state=wrong&code=private-code"
			case "missing code":
				path = "/oauth/meta/callback?state=" + attempt.state
			case "denied":
				path = "/oauth/meta/callback?state=" + attempt.state + "&error=private-provider-error"
			case "duplicate state":
				path += "&state=" + attempt.state
			case "duplicate code":
				path += "&code=second"
			case "code and error":
				path += "&error=private-provider-error"
			case "expired":
				h.clock.unix.Add(600)
			}
			response := h.requestWithToken("GET", path, "", "", cookies...)
			requireMetaRedirect(t, response, false)
			if h.state().Meta.Status != "disconnected" {
				t.Fatal("failed callback connected")
			}
			if scenario == "missing code" || scenario == "denied" {
				requireMetaRedirect(t, h.callback(attempt, "retry"), false)
			}
		})
	}
	if strings.Contains(h.logs.text(), "private-code") || strings.Contains(h.logs.text(), "private-provider-error") {
		t.Fatal("callback secrets in logs")
	}
}

func TestMetaTokenValidationAndMaintenance(t *testing.T) {
	pool := migratedPostgres(t)
	for _, scenario := range []string{"wrong app", "missing scopes", "invalid", "missing expiry", "malformed expiry", "negative expiry", "null data expiry", "bad data expiry", "wrong subject", "bad exchange", "outage"} {
		t.Run(scenario, func(t *testing.T) {
			h := newMetaHarness(t, pool)
			h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
				if scenario == "bad exchange" && strings.HasSuffix(r.URL.Path, "access_token") {
					writeMetaJSON(w, map[string]any{})
					return true
				}
				if scenario == "outage" {
					http.Error(w, "secret-provider-error", 503)
					return true
				}
				if r.URL.Path == "/v25.0/me" && scenario == "wrong subject" {
					writeMetaJSON(w, map[string]any{"id": "999"})
					return true
				}
				if r.URL.Path != "/v25.0/debug_token" {
					return false
				}
				data := userMetaInspection()
				switch scenario {
				case "wrong app":
					data["app_id"] = "000"
				case "missing scopes":
					data["scopes"] = []string{"ads_read"}
				case "invalid":
					data = map[string]any{"is_valid": false}
				case "missing expiry":
					delete(data, "expires_at")
				case "malformed expiry":
					data["expires_at"] = "never"
				case "negative expiry":
					data["expires_at"] = -1
				case "null data expiry":
					data["data_access_expires_at"] = nil
				case "bad data expiry":
					data["data_access_expires_at"] = "never"
				}
				writeMetaJSON(w, map[string]any{"data": data})
				return true
			})
			attempt := h.authorize()
			requireMetaRedirect(t, h.callback(attempt, "bad"), false)
			h.boundary.set(nil)
			requireMetaRedirect(t, h.callback(attempt, "retry"), false)
			if h.state().Meta.Status != "disconnected" {
				t.Fatal("invalid credential accepted")
			}
		})
	}
	t.Run("earliest expiry survives later zero and reads stay local", func(t *testing.T) {
		h := newMetaHarness(t, pool)
		h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != "/v25.0/debug_token" {
				return false
			}
			data := userMetaInspection()
			data["expires_at"] = h.clock.unix.Load() + 3600
			data["data_access_expires_at"] = h.clock.unix.Load() + 60
			writeMetaJSON(w, map[string]any{"data": data})
			return true
		})
		h.connect("finite")
		h.boundary.set(nil)
		requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
		h.clock.unix.Add(60)
		calls := h.boundary.count()
		if h.state().Meta.Status != "needs_reauthorization" || h.boundary.count() != calls {
			t.Fatal("local expiry not respected")
		}
		requireMetaError(t, h.request("GET", metaBase+"/assets", ""), 409, "connection_not_ready")
		if h.boundary.count() != calls {
			t.Fatal("expired credential called Meta")
		}
		h.rebuild(true)
		if h.state().Meta.Dataset == nil {
			t.Fatal("expiry discarded snapshot")
		}
		h.connect("user-restored")
		if h.state().Meta.Status != "delivery_authorization_required" {
			t.Fatal("reconnection did not recover")
		}
	})
	for _, scenario := range []string{"invalid token", "scope loss", "resource invalid", "inventory denied", "asset denied", "asset permission range", "app auth", "throttle", "server", "malformed", "transport"} {
		t.Run(scenario, func(t *testing.T) {
			h := newMetaHarness(t, pool)
			h.onBehalfOf = true
			h.rebuild(true)
			h.connect("maintenance")
			requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
			h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
				path := r.URL.Path
				if scenario == "transport" {
					conn, _, err := w.(http.Hijacker).Hijack()
					if err != nil {
						t.Error(err)
					} else {
						_ = conn.Close()
					}
					return true
				}
				if path == "/v25.0/debug_token" {
					switch scenario {
					case "invalid token":
						writeMetaJSON(w, map[string]any{"data": map[string]any{"is_valid": false}})
						return true
					case "scope loss":
						data := validMetaInspection()
						data["scopes"] = []string{}
						writeMetaJSON(w, map[string]any{"data": data})
						return true
					case "app auth":
						writeMetaJSON(w, map[string]any{"error": map[string]any{"code": 190, "message": "private-provider-error"}})
						return true
					case "throttle":
						w.WriteHeader(429)
						writeMetaJSON(w, map[string]any{"error": map[string]any{"code": 4}})
						return true
					case "server":
						http.Error(w, "private-provider-error", 500)
						return true
					case "malformed":
						writeMetaJSON(w, map[string]any{"data": nil})
						return true
					}
				}
				if (scenario == "resource invalid" || scenario == "inventory denied") && strings.HasSuffix(path, "owned_ad_accounts") {
					code := 190
					if scenario == "inventory denied" {
						code = 200
					}
					writeMetaJSON(w, map[string]any{"error": map[string]any{"code": code}})
					return true
				}
				if (scenario == "asset denied" || scenario == "asset permission range") && strings.HasSuffix(path, "adspixels") {
					code := 200
					if scenario == "asset permission range" {
						code = 299
					}
					writeMetaJSON(w, map[string]any{"error": map[string]any{"code": code}})
					return true
				}
				return false
			})
			expectedStatus, expectedCode, state := 503, "provider_unavailable", "connected"
			if scenario == "invalid token" || scenario == "scope loss" || scenario == "resource invalid" || scenario == "inventory denied" {
				expectedStatus, expectedCode, state = 409, "connection_not_ready", "needs_reauthorization"
			}
			if scenario == "asset denied" || scenario == "asset permission range" {
				expectedStatus, expectedCode = 409, "asset_unavailable"
			}
			selectionBody := metaSelectionBody
			if scenario == "asset denied" || scenario == "asset permission range" {
				selectionBody = `{"ad_account_id":"act_124"}`
			}
			requireMetaError(t, h.request("PUT", metaBase+"/selection", selectionBody), expectedStatus, expectedCode)
			before := h.boundary.count()
			got := h.state()
			if got.Meta.Status != state || got.Meta.Dataset == nil || h.boundary.count() != before {
				t.Fatalf("maintenance state %+v", got.Meta)
			}
			if strings.Contains(h.logs.text(), "private-provider-error") {
				t.Fatal("raw provider error in logs")
			}
		})
	}
}

func TestMetaInventoryPaginationAndNetworkFailures(t *testing.T) {
	pool := migratedPostgres(t)
	for _, scenario := range []string{"empty", "empty next page", "repeat cursor", "foreign origin", "wrong path", "missing cursor", "null next", "empty next", "null paging", "redirect", "failed later page", "missing metadata", "oversize"} {
		t.Run(scenario, func(t *testing.T) {
			h := newMetaHarness(t, pool)
			h.connect("inventory")
			h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
				if scenario == "empty" && strings.HasPrefix(r.URL.Path, "/v25.0/999/") {
					writeMetaJSON(w, map[string]any{"data": []any{}})
					return true
				}
				if r.URL.Path != "/v25.0/999/owned_ad_accounts" {
					return false
				}
				next := h.boundary.server.URL + r.URL.Path + "?after=page2&access_token=untrusted"
				switch scenario {
				case "empty next page":
					if r.URL.Query().Get("after") == "page2" {
						return false
					}
				case "repeat cursor":
				case "foreign origin":
					next = "https://attacker.invalid/v25.0/999/owned_ad_accounts?after=page2"
				case "wrong path":
					next = h.boundary.server.URL + "/other?after=page2"
				case "missing cursor":
					next = h.boundary.server.URL + r.URL.Path
				case "null next":
					writeMetaJSON(w, map[string]any{"data": []any{}, "paging": map[string]any{"next": nil}})
					return true
				case "empty next":
					writeMetaJSON(w, map[string]any{"data": []any{}, "paging": map[string]any{"next": ""}})
					return true
				case "null paging":
					writeMetaJSON(w, map[string]any{"data": []any{}, "paging": nil})
					return true
				case "redirect":
					http.Redirect(w, r, "https://attacker.invalid", 302)
					return true
				case "failed later page":
					if r.URL.Query().Get("after") == "page2" {
						http.Error(w, "failed", 500)
						return true
					}
				case "missing metadata":
					writeMetaJSON(w, map[string]any{"data": []any{map[string]any{"id": "act_123"}}})
					return true
				case "oversize":
					_, _ = w.Write([]byte(strings.Repeat(" ", 2<<20) + "{}"))
					return true
				}
				writeMetaJSON(w, map[string]any{"data": []any{}, "paging": map[string]any{"next": next}})
				return true
			})
			response := h.request("GET", metaBase+"/assets", "")
			if scenario == "empty" || scenario == "empty next page" {
				requireMetaStatus(t, response, 200)
				var assets assetsResponse
				_ = json.Unmarshal(response.Body.Bytes(), &assets)
				if scenario == "empty" && (assets.AdAccounts == nil || len(assets.AdAccounts) != 0) {
					t.Fatalf("empty inventory: %s", response.Body)
				}
				if scenario == "empty next page" && len(assets.AdAccounts) != 2 {
					t.Fatalf("next page lost: %s", response.Body)
				}
			} else {
				requireMetaError(t, response, 503, "provider_unavailable")
			}
			if h.state().Meta.Status != "selection_required" {
				t.Fatal("network failure invalidated credentials")
			}
		})
	}
}

func TestMetaUnavailableConfigurationAndPersistenceFailures(t *testing.T) {
	h := newMetaHarness(t, migratedPostgres(t))
	h.rebuild(false)
	requireMetaError(t, h.request("POST", metaBase+"/authorize", "{}"), 503, "provider_unavailable")
	requireMetaError(t, h.request("GET", metaBase+"/assets", ""), 503, "provider_unavailable")
	requireMetaRedirect(t, h.requestWithToken("GET", "/oauth/meta/callback?state=x&code=y", "", ""), false)
	if h.state().Meta.Status != "disconnected" {
		t.Fatal("unconfigured state")
	}
	h.rebuild(true)
	h.connect("persisted")
	requireMetaStatus(t, h.request("PUT", metaBase+"/selection", metaSelectionBody), 200)
	attempt := h.authorize()
	restore := failMetaDatabaseWrites(t, h.pool)
	requireMetaRedirect(t, h.callback(attempt, "delivery-write-failure"), false)
	requireMetaError(t, h.request("PUT", metaBase+"/selection", `{"ad_account_id":"act_124"}`), 503, "service_unavailable")
	restore()
	h.rebuild(true)
	if state := h.state(); state.Meta.Status != "delivery_authorization_required" || state.Meta.Dataset.ID != "888" {
		t.Fatalf("write failure lost prior state: %+v", state.Meta)
	}
	requireMetaRedirect(t, h.callback(attempt, "retry"), false)
	otherTenantAttempt := h.authorizeFor(h.otherToken)
	firstTenantAttempt := h.authorize()
	swappedCookie := *firstTenantAttempt.cookie
	swappedCookie.Value = otherTenantAttempt.cookie.Value
	requireMetaRedirect(t, h.requestWithToken("GET", "/oauth/meta/callback?state="+firstTenantAttempt.state+"&code=x", "", "", &swappedCookie), false)
	requireMetaRedirect(t, h.callback(otherTenantAttempt, "other-tenant"), true)
	if h.state().Meta.Status != "delivery_authorization_required" {
		t.Fatal("other tenant callback changed this tenant")
	}
	// The browser binding is independent of both Clerk identity and OAuth state.
	otherAttempt := h.authorize()
	wrong := *otherAttempt.cookie
	wrong.Value = url.QueryEscape("another browser")
	requireMetaRedirect(t, h.requestWithToken("GET", "/oauth/meta/callback?state="+otherAttempt.state+"&code=x", "", h.otherToken, &wrong), false)
	requireMetaRedirect(t, h.callback(otherAttempt, "user-proper-browser"), true)
}

func TestProviderApplicationAssemblyRegistersRoutes(t *testing.T) {
	pool := migratedPostgres(t)
	for _, configured := range []bool{false, true} {
		t.Run(strconv.FormatBool(configured), func(t *testing.T) {
			staticDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("mithril"), 0600); err != nil {
				t.Fatal(err)
			}
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			port := listener.Addr().(*net.TCPAddr).Port
			_ = listener.Close()
			settings := config.Serve{Port: port, DatabaseURL: pool.Config().ConnString(), StaticDir: staticDir,
				ClerkSecretKey: "sk_test_synthetic", CredentialKeyring: providerTestKeyring(t), ShutdownTimeout: time.Second}
			if configured {
				settings.Meta = config.Meta{AppID: "1234", AppSecret: "synthetic-meta-secret", LoginConfigID: "5678",
					RedirectURI: "https://mithril.test/oauth/meta/callback"}
			}
			ctx, cancel := context.WithCancel(context.Background())
			result := make(chan error, 1)
			go func() { result <- app.Serve(ctx, settings, slog.New(slog.NewTextHandler(io.Discard, nil))) }()
			defer func() {
				cancel()
				select {
				case err := <-result:
					if err != nil {
						t.Error(err)
					}
				case <-time.After(3 * time.Second):
					t.Error("application did not stop")
				}
			}()
			address := "http://127.0.0.1:" + strconv.Itoa(port)
			client := &http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			deadline := time.Now().Add(5 * time.Second)
			for {
				response, err := client.Get(address + "/health")
				if err == nil {
					_ = response.Body.Close()
					if response.StatusCode != 200 {
						t.Fatalf("health status %d", response.StatusCode)
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("application did not start")
				}
				time.Sleep(10 * time.Millisecond)
			}
			for _, route := range []struct {
				method, path string
				status       int
			}{
				{"GET", "/api/v1/connections", 401}, {"POST", metaBase + "/authorize", 401},
				{"POST", "/api/v1/connections/square/authorize", 401},
				{"GET", "/oauth/square/callback?code=private-code&state=private-state", 302},
				{"GET", metaBase + "/assets", 401}, {"PUT", metaBase + "/selection", 401},
				{"GET", "/oauth/meta/callback?code=private-code&state=private-state", 303},
				{"GET", "/api/v1/missing", 404}, {"GET", "/connections", 200},
			} {
				request, _ := http.NewRequest(route.method, address+route.path, strings.NewReader("{}"))
				response, err := client.Do(request)
				if err != nil {
					t.Fatal(err)
				}
				_ = response.Body.Close()
				if response.StatusCode != route.status {
					t.Fatalf("%s: %d, want %d", route.path, response.StatusCode, route.status)
				}
			}
		})
	}
}

func requireMetaJSON(t *testing.T, body, expected string) {
	t.Helper()
	var got, want any
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("JSON = %s, want %s", body, expected)
	}
}

func TestMetaReconnectInspectsExtensionWithoutLifetime(t *testing.T) {
	pool := migratedPostgres(t)
	for _, scenario := range []string{"omitted", "zero", "null", "negative", "oversized", "missing token", "invalid token", "wrong subject", "expired", "wrong app", "wrong type", "missing permission"} {
		t.Run(scenario, func(t *testing.T) {
			h := newMetaHarness(t, pool)
			h.connect("initial")
			before := h.state()
			inspected := false
			h.boundary.set(func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path == "/v25.0/oauth/access_token" && r.URL.Query().Get("grant_type") == "fb_exchange_token" {
					response := map[string]any{"access_token": "synthetic-reconnected-token"}
					switch scenario {
					case "zero":
						response["expires_in"] = 0
					case "null":
						response["expires_in"] = nil
					case "negative":
						response["expires_in"] = -1
					case "oversized":
						response["expires_in"] = int64(3153600001)
					case "missing token":
						delete(response, "access_token")
					}
					writeMetaJSON(w, response)
					return true
				}
				if r.URL.Path == "/v25.0/debug_token" && r.URL.Query().Get("input_token") == "synthetic-reconnected-token" {
					inspected = true
					data := validMetaInspection()
					data["type"] = "USER"
					switch scenario {
					case "invalid token":
						data["is_valid"] = false
					case "wrong subject":
						data["user_id"] = "999999"
					case "expired":
						data["expires_at"] = 1
					case "wrong app":
						data["app_id"] = "999999"
					case "wrong type":
						data["type"] = "SYSTEM_USER"
					case "missing permission":
						data["scopes"] = []string{"public_profile"}
					}
					writeMetaJSON(w, map[string]any{"data": data})
					return true
				}
				return false
			})
			success := scenario == "omitted" || scenario == "zero" || scenario == "null"
			requireMetaRedirect(t, h.callback(h.authorize(), "reconnect"), success)
			if success {
				if !inspected {
					t.Fatal("accepted token without inspection")
				}
				h.rebuild(true)
				requireMetaStatus(t, h.request("GET", metaBase+"/assets", ""), 200)
			} else if got := h.state(); !reflect.DeepEqual(got, before) {
				t.Fatal("failed reconnect changed previous connection")
			}
		})
	}
}
