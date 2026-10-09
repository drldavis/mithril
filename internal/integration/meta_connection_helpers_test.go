package integration_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/drldavis/mithril/internal/auth"
	"github.com/drldavis/mithril/internal/handler"
	"github.com/drldavis/mithril/internal/httpapi"
	"github.com/drldavis/mithril/internal/meta"
	authmiddleware "github.com/drldavis/mithril/internal/middleware"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

const metaBase = "/api/v1/connections/meta"
const metaSelectionBody = `{"ad_account_id":"act_123"}`

type metaClock struct{ unix atomic.Int64 }

func (c *metaClock) now() time.Time { return time.Unix(c.unix.Load(), 0).UTC() }

type metaLog struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (l *metaLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buffer.Write(p)
}
func (l *metaLog) text() string { l.mu.Lock(); defer l.mu.Unlock(); return l.buffer.String() }

type metaBoundary struct {
	t               *testing.T
	server          *httptest.Server
	mu              sync.Mutex
	override        func(http.ResponseWriter, *http.Request) bool
	calls           []string
	datasetCreated  bool
	creates         int
	associated      map[string]bool
	managedBusiness bool
	assignedUsers   map[string]bool
}

func (b *metaBoundary) set(override func(http.ResponseWriter, *http.Request) bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.override = override
}
func (b *metaBoundary) count() int       { b.mu.Lock(); defer b.mu.Unlock(); return len(b.calls) }
func (b *metaBoundary) createCount() int { b.mu.Lock(); defer b.mu.Unlock(); return b.creates }

func (b *metaBoundary) serve(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	b.calls = append(b.calls, r.URL.Path)
	override := b.override
	b.mu.Unlock()
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		b.t.Errorf("unexpected Meta method %s", r.Method)
	}
	if r.URL.Path != "/v25.0/oauth/access_token" {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		proof := hmac.New(sha256.New, []byte("synthetic-meta-secret"))
		_, _ = proof.Write([]byte(token))
		providedProof := r.URL.Query().Get("appsecret_proof")
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			providedProof = r.Form.Get("appsecret_proof")
		}
		if token == "" || providedProof != hex.EncodeToString(proof.Sum(nil)) {
			b.t.Error("Meta request missing bearer or valid appsecret_proof")
		}
		if r.URL.Query().Get("access_token") != "" {
			b.t.Error("bearer token sent as query parameter")
		}
	}
	if override != nil && override(w, r) {
		return
	}
	b.respond(w, r)
}

func (b *metaBoundary) respond(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/v25.0/oauth/access_token":
		if r.URL.Query().Get("grant_type") == "fb_exchange_token" {
			if r.Method != http.MethodGet {
				b.t.Error("extension must use documented GET")
			}
			_ = r.ParseForm()
			if r.Form.Get("grant_type") != "fb_exchange_token" || r.Form.Get("fb_exchange_token") == "" {
				b.t.Error("incorrect user-token extension")
			}
			writeMetaJSON(w, map[string]any{"access_token": "synthetic-token-extended-" + strings.TrimPrefix(r.Form.Get("fb_exchange_token"), "synthetic-token-"), "expires_in": 5184000})
			return
		}
		if r.URL.Query().Get("client_id") != "1234" || r.URL.Query().Get("client_secret") != "synthetic-meta-secret" ||
			r.URL.Query().Get("redirect_uri") != "https://mithril.test/oauth/meta/callback" {
			b.t.Error("incorrect exchange parameters")
		}
		writeMetaJSON(w, map[string]any{"access_token": "synthetic-token-" + r.URL.Query().Get("code")})
	case "/v25.0/debug_token":
		if r.Header.Get("Authorization") != "Bearer 1234|synthetic-meta-secret" || r.URL.Query().Get("input_token") == "" {
			b.t.Error("incorrect inspection authentication")
		}
		inspection := validMetaInspection()
		inputToken := r.URL.Query().Get("input_token")
		if strings.Contains(inputToken, "partner") {
			inspection["user_id"] = "321"
		} else if strings.Contains(inputToken, "client-system") {
			inspection["user_id"] = "654"
		} else if !strings.Contains(inputToken, "delivery") {
			inspection["type"] = "USER"
			inspection["expires_at"] = time.Now().Add(60 * 24 * time.Hour).Unix()
			inspection["scopes"] = []string{"ads_management", "business_management"}
		}
		writeMetaJSON(w, map[string]any{"data": inspection})
	case "/v25.0/789/accounts", "/v25.0/654/accounts":
		writeMetaJSON(w, map[string]any{"data": []any{map[string]string{"id": "321", "access_token": "synthetic-page-token"}}})
	case "/v25.0/999/owned_pages":
		writeMetaJSON(w, map[string]any{"data": []any{map[string]string{"id": "321"}}})
	case "/v25.0/999/client_pages", "/v25.0/654/assigned_pages", "/v25.0/321/leadgen_forms":
		writeMetaJSON(w, map[string]any{"data": []any{}})
	case "/v25.0/321/assigned_users":
		if r.Method != http.MethodPost {
			b.t.Error("unexpected Page assignment read")
		}
		writeMetaJSON(w, map[string]bool{"success": true})
	case "/v25.0/me":
		id := "789"
		if strings.Contains(r.Header.Get("Authorization"), "client-system") {
			id = "654"
		}
		writeMetaJSON(w, map[string]any{"id": id, "client_business_id": "999"})
	case "/v25.0/999/access_token":
		b.mu.Lock()
		managed := b.managedBusiness
		b.mu.Unlock()
		if !managed {
			w.WriteHeader(http.StatusBadRequest)
			writeMetaJSON(w, map[string]any{"error": map[string]any{"code": 1, "error_subcode": 1690164}})
			return
		}
		if r.Form.Get("app_id") != "1234" || (r.Form.Get("scope") != "business_management,ads_management,ads_read" && r.Form.Get("scope") != "business_management,ads_management,ads_read,leads_retrieval,pages_show_list,pages_read_engagement,pages_manage_ads") ||
			r.Header.Get("Authorization") != "Bearer synthetic-partner-token" {
			b.t.Error("incorrect client system-user mint")
		}
		writeMetaJSON(w, map[string]any{"access_token": "synthetic-client-system-token"})
	case "/v25.0/9876/managed_businesses":
		if r.Method != http.MethodPost || r.Form.Get("existing_client_business_id") != "999" ||
			!strings.Contains(r.Header.Get("Authorization"), "synthetic-token-extended-") {
			b.t.Error("incorrect on-behalf-of relationship request")
		}
		b.mu.Lock()
		b.managedBusiness = true
		b.mu.Unlock()
		writeMetaJSON(w, map[string]any{"id": "999"})
	case "/v25.0/act_123/assigned_users":
		b.mu.Lock()
		assigned := b.assignedUsers[r.URL.Path]
		b.mu.Unlock()
		if r.Method == http.MethodGet {
			rows := []any{}
			if assigned {
				rows = append(rows, map[string]any{"id": "654", "tasks": []string{"ADVERTISE", "ANALYZE"}})
			}
			writeMetaJSON(w, map[string]any{"data": rows})
			return
		}
		if r.Form.Get("business") != "" || r.Form.Get("user") != "654" || r.Form.Get("tasks") != `["ADVERTISE","ANALYZE"]` {
			b.t.Error("incorrect asset assignment")
		}
		b.mu.Lock()
		if b.assignedUsers == nil {
			b.assignedUsers = map[string]bool{}
		}
		b.assignedUsers[r.URL.Path] = true
		b.mu.Unlock()
		writeMetaJSON(w, map[string]any{"success": true})
	case "/v25.0/me/businesses":
		writeMetaJSON(w, map[string]any{"data": []any{map[string]any{"id": "999"}}})
	case "/v25.0/888":
		writeMetaJSON(w, map[string]any{"id": "888", "name": "Flywheel Purchases"})
	case "/v25.0/999/owned_ad_accounts":
		writeMetaJSON(w, map[string]any{"data": []any{map[string]any{"id": "act_123", "name": "Pineapple Ads", "currency": "USD", "timezone_name": "America/Denver"}, map[string]any{"id": "act_124", "name": "Other Ads", "currency": "CAD", "timezone_name": "America/Toronto"}}})
	case "/v25.0/999/client_ad_accounts":
		writeMetaJSON(w, map[string]any{"data": []any{map[string]any{"id": "act_123", "name": "Pineapple Ads", "currency": "USD", "timezone_name": "America/Denver"}}})
	case "/v25.0/999/ads_dataset":
		if r.Method == http.MethodPost {
			if r.Form.Get("name") != "Flywheel Purchases" || r.Form.Get("ad_account_id") != "" {
				b.t.Error("incorrect dataset creation")
			}
			b.mu.Lock()
			b.datasetCreated = true
			b.creates++
			b.mu.Unlock()
			writeMetaJSON(w, map[string]any{"id": "888"})
			return
		}
		b.mu.Lock()
		created := b.datasetCreated
		b.mu.Unlock()
		rows := []any{map[string]any{"id": "456", "name": "Pineapple Dataset"}}
		if created {
			rows = append(rows, map[string]any{"id": "888", "name": "Flywheel Purchases"})
		}
		writeMetaJSON(w, map[string]any{"data": rows})
	case "/v25.0/act_123/adspixels", "/v25.0/act_124/adspixels":
		account := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v25.0/"), "/adspixels")
		b.mu.Lock()
		linked := b.associated[account]
		b.mu.Unlock()
		rows := []any{map[string]any{"id": "456", "name": "Pineapple Dataset"}}
		if linked {
			rows = append(rows, map[string]any{"id": "888", "name": "Flywheel Purchases"})
		}
		writeMetaJSON(w, map[string]any{"data": rows})
	case "/v25.0/888/shared_accounts":
		if r.Method != http.MethodPost || r.Form.Get("business") != "999" ||
			(r.Form.Get("account_id") != "123" && r.Form.Get("account_id") != "124") {
			writeMetaJSON(w, map[string]any{"error": map[string]any{"code": 100}})
			return
		}
		b.mu.Lock()
		if b.associated == nil {
			b.associated = map[string]bool{}
		}
		b.associated["act_"+r.Form.Get("account_id")] = true
		b.mu.Unlock()
		writeMetaJSON(w, map[string]any{"success": true})
	default:
		b.t.Errorf("unexpected Meta path %s", r.URL.Path)
		http.Error(w, "unexpected request", 500)
	}
}

func validMetaInspection() map[string]any {
	return map[string]any{"app_id": "1234", "is_valid": true, "user_id": "789", "type": "SYSTEM_USER", "expires_at": 0,
		"scopes": []string{"ads_read", "ads_management", "business_management", "pages_read_engagement", "pages_show_list", "leads_retrieval", "pages_manage_ads"}}
}
func userMetaInspection() map[string]any {
	inspection := validMetaInspection()
	inspection["type"] = "USER"
	inspection["scopes"] = []string{"ads_management", "business_management"}
	inspection["expires_at"] = time.Now().Add(60 * 24 * time.Hour).Unix()
	return inspection
}
func writeMetaJSON(w http.ResponseWriter, value any) { _ = json.NewEncoder(w).Encode(value) }

type metaHarness struct {
	t          *testing.T
	pool       *pgxpool.Pool
	boundary   *metaBoundary
	clock      *metaClock
	logs       *metaLog
	router     http.Handler
	token      string
	otherToken string
	keySource  *integrationSigningKeySource
	directory  *organizationDirectoryStub
	onBehalfOf bool
}

func newMetaHarness(t *testing.T, pool *pgxpool.Pool) *metaHarness {
	t.Helper()
	privateKey := integrationRSAKey(t)
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	org := "org_meta_" + suffix
	otherOrg := org + "_other"
	h := &metaHarness{t: t, pool: pool, clock: &metaClock{}, logs: &metaLog{},
		keySource: &integrationSigningKeySource{keys: map[string]*clerk.JSONWebKey{"trusted": integrationPublicJWK("trusted", privateKey)}},
		directory: &organizationDirectoryStub{names: map[string]string{org: "Meta Tenant", otherOrg: "Other Meta Tenant"}}}
	h.clock.unix.Store(time.Now().Unix())
	h.token = integrationToken(t, privateKey, "trusted", authenticationTestTime.Add(time.Hour), "user_"+suffix, org)
	h.otherToken = integrationToken(t, privateKey, "trusted", authenticationTestTime.Add(time.Hour), "other_"+suffix, otherOrg)
	h.boundary = &metaBoundary{t: t}
	h.boundary.server = httptest.NewServer(http.HandlerFunc(h.boundary.serve))
	t.Cleanup(h.boundary.server.Close)
	h.rebuild(true)
	for _, token := range []string{h.token, h.otherToken} {
		if response := h.requestWithToken("GET", "/api/v1/me", "", token); response.Code != 200 {
			t.Fatalf("provision: %s", response.Body)
		}
	}
	return h
}

func (h *metaHarness) rebuild(configured bool) {
	h.t.Helper()
	verifier := auth.NewClerkVerifierWithSource(h.keySource, integrationClock{}, time.Hour)
	identity := service.NewIdentityService(store.NewIdentityStore(h.pool), h.directory)
	authentication := authmiddleware.NewAuthentication(verifier, identity)
	var client *meta.Client
	if configured {
		config := meta.Config{AppID: "1234", AppSecret: "synthetic-meta-secret", LoginConfigID: "5678",
			RedirectURI: "https://mithril.test/oauth/meta/callback"}
		if h.onBehalfOf {
			config.PartnerBusinessID = "9876"
			config.PartnerSystemUserToken = "synthetic-partner-token"
		}
		client = meta.NewClientWithHTTP(config, h.boundary.server.Client().Transport, h.boundary.server.URL+"/v25.0")
	}
	connectionStore := store.NewMetaConnectionStore(h.pool)
	credentials := newProviderCredentialService(h.pool, providerTestKeyring(h.t))
	staticDir := h.t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("mithril"), 0600); err != nil {
		h.t.Fatal(err)
	}
	router, err := httpapi.New(h.pool, staticDir, slog.New(slog.NewJSONHandler(h.logs, nil)), &httpapi.ProtectedRoutes{
		Authentication: authentication.Handle, Me: handler.NewMe(),
		Connections: handler.NewConnections(service.NewConnectionsService(store.NewSquareStore(h.pool), connectionStore, h.clock.now)),
		Meta:        handler.NewMetaConnection(service.NewMetaConnectionService(connectionStore, credentials, client, h.clock.now), true),
	})
	if err != nil {
		h.t.Fatal(err)
	}
	h.router = router
}

func (h *metaHarness) requestWithToken(method, path, body, token string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	request.Header.Set("Content-Type", "application/json")
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	h.router.ServeHTTP(response, request)
	return response
}
func (h *metaHarness) request(method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	return h.requestWithToken(method, path, body, h.token, cookies...)
}

type metaAttempt struct {
	state  string
	cookie *http.Cookie
	url    *url.URL
}

func (h *metaHarness) authorize() metaAttempt {
	h.t.Helper()
	return h.authorizeWithPurpose(h.token, "")
}

func (h *metaHarness) authorizeFor(token string) metaAttempt {
	return h.authorizeWithPurpose(token, "")
}

func (h *metaHarness) authorizeWithPurpose(token, purpose string) metaAttempt {
	h.t.Helper()
	requestBody := "{}"
	if purpose != "" {
		requestBody = fmt.Sprintf(`{"purpose":%q}`, purpose)
	}
	response := h.requestWithToken("POST", metaBase+"/authorize", requestBody, token)
	requireMetaStatus(h.t, response, 200)
	var body struct {
		URL string `json:"authorization_url"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		h.t.Fatal(err)
	}
	parsed, err := url.Parse(body.URL)
	if err != nil {
		h.t.Fatal(err)
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		h.t.Fatalf("authorization cookies: %v", cookies)
	}
	return metaAttempt{state: parsed.Query().Get("state"), cookie: cookies[0], url: parsed}
}
func (h *metaHarness) callback(attempt metaAttempt, code string) *httptest.ResponseRecorder {
	return h.requestWithToken("GET", "/oauth/meta/callback?"+url.Values{"state": {attempt.state}, "code": {code}}.Encode(), "", "", attempt.cookie)
}
func (h *metaHarness) connect(code string) {
	h.t.Helper()
	response := h.callback(h.authorize(), code)
	requireMetaRedirect(h.t, response, true)
}

func (h *metaHarness) state() connectionsResponse {
	h.t.Helper()
	response := h.request("GET", "/api/v1/connections", "")
	requireMetaStatus(h.t, response, 200)
	var body connectionsResponse
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		h.t.Fatal(err)
	}
	return body
}
func requireMetaStatus(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d; body %s", response.Code, status, response.Body)
	}
	if response.Header().Get("X-Request-ID") == "" {
		t.Fatal("missing request ID")
	}
}
func requireMetaError(t *testing.T, response *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	requireMetaStatus(t, response, status)
	var body struct {
		Error struct {
			Code      string `json:"code"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Error.Code != code || body.Error.RequestID == "" {
		t.Fatalf("error envelope: %s", response.Body)
	}
}
func requireMetaRedirect(t *testing.T, response *httptest.ResponseRecorder, success bool) {
	t.Helper()
	requireMetaStatus(t, response, 303)
	want := "/connections?provider=meta&result=failed&code=authorization_failed"
	if success {
		want = "/connections?provider=meta&result=authorized"
	}
	if response.Header().Get("Location") != want || response.Header().Get("Cache-Control") != "no-store" ||
		response.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("callback headers: %v", response.Header())
	}
}

func failMetaDatabaseWrites(t *testing.T, pool *pgxpool.Pool) func() {
	t.Helper()
	// A real PostgreSQL write failure at the system boundary; observations remain HTTP-only.
	_, err := pool.Exec(context.Background(), `CREATE FUNCTION reject_meta_write() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN
            IF TG_OP = 'INSERT' OR NEW.credentials_ciphertext IS DISTINCT FROM OLD.credentials_ciphertext
                OR NEW.meta_ad_account_id IS DISTINCT FROM OLD.meta_ad_account_id THEN
                RAISE EXCEPTION 'synthetic database write failure';
            END IF;
            RETURN NEW;
        END $$;
        CREATE TRIGGER reject_meta_write BEFORE INSERT OR UPDATE ON provider_connections
        FOR EACH ROW EXECUTE FUNCTION reject_meta_write();`)
	if err != nil {
		t.Fatal(err)
	}
	return func() {
		if _, err := pool.Exec(context.Background(), `DROP TRIGGER reject_meta_write ON provider_connections; DROP FUNCTION reject_meta_write();`); err != nil {
			t.Error(err)
		}
	}
}

type accountResponse struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Timezone string `json:"timezone"`
}
type datasetResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type assetsResponse struct {
	AdAccounts []accountResponse `json:"ad_accounts"`
	Datasets   []datasetResponse `json:"datasets"`
}
type connectionsResponse struct {
	Square struct {
		Status       string  `json:"status"`
		MerchantName *string `json:"merchant_name"`
		LastSyncedAt *string `json:"last_synced_at"`
		SyncStatus   string  `json:"sync_status"`
	} `json:"square"`
	Meta struct {
		Status          string           `json:"status"`
		AdAccount       *accountResponse `json:"ad_account"`
		Dataset         *datasetResponse `json:"dataset"`
		LastReportedAt  *string          `json:"last_reported_at"`
		ReportingStatus string           `json:"reporting_status"`
	} `json:"meta"`
	Tracking struct {
		Status    string  `json:"status"`
		StartedAt *string `json:"started_at"`
	} `json:"tracking"`
}
