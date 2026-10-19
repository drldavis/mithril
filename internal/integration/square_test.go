package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/drldavis/mithril/internal/auth"
	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/handler"
	"github.com/drldavis/mithril/internal/httpapi"
	authmiddleware "github.com/drldavis/mithril/internal/middleware"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/square"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type squareClock struct {
	mu   sync.Mutex
	time time.Time
}

func (c *squareClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.time }
func (c *squareClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.time = c.time.Add(d)
}

type squareLog struct {
	mu sync.Mutex
	bytes.Buffer
}

func (b *squareLog) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.Buffer.Write(p)
}
func (b *squareLog) Text() string { b.mu.Lock(); defer b.mu.Unlock(); return b.Buffer.String() }

type squareTransport struct{ target *url.URL }

func (t squareTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	copy.URL.Scheme = t.target.Scheme
	copy.URL.Host = t.target.Host
	return http.DefaultTransport.RoundTrip(copy)
}

type squareRequest struct {
	Path          string
	Query         url.Values
	Authorization string
	Body          map[string]string
}
type squareNetwork struct {
	mu        sync.Mutex
	clock     *squareClock
	merchant  string
	locations []string
	payments  []map[string]any
	customers map[string]map[string]any
	requests  []squareRequest
	override  func(http.ResponseWriter, *http.Request) bool
}

func (n *squareNetwork) change(fn func(*squareNetwork)) { n.mu.Lock(); defer n.mu.Unlock(); fn(n) }
func (n *squareNetwork) seen() []squareRequest {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]squareRequest(nil), n.requests...)
}
func (n *squareNetwork) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	if r.Method == http.MethodPost {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	n.mu.Lock()
	n.requests = append(n.requests, squareRequest{Path: r.URL.Path, Query: r.URL.Query(), Authorization: r.Header.Get("Authorization"), Body: body})
	override := n.override
	n.mu.Unlock()
	if override != nil && override(w, r) {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	var result any
	switch {
	case r.URL.Path == "/oauth2/token":
		result = map[string]any{"access_token": "secret-access-" + n.merchant, "refresh_token": "secret-refresh-" + n.merchant, "merchant_id": n.merchant, "token_type": "bearer", "expires_at": n.clock.Now().Add(30 * 24 * time.Hour)}
	case r.URL.Path == "/v2/locations":
		locations := []map[string]string{}
		for _, id := range n.locations {
			locations = append(locations, map[string]string{"id": id, "status": "INACTIVE"})
		}
		result = map[string]any{"locations": locations}
	case r.URL.Path == "/v2/merchants/me":
		result = map[string]any{"merchant": map[string]string{"business_name": "Pineapple"}}
	case r.URL.Path == "/v2/payments":
		matches := []map[string]any{}
		begin, _ := time.Parse(time.RFC3339Nano, r.URL.Query().Get("updated_at_begin_time"))
		end, _ := time.Parse(time.RFC3339Nano, r.URL.Query().Get("updated_at_end_time"))
		for _, p := range n.payments {
			updated := p["updated_at"].(time.Time)
			if p["location_id"] == r.URL.Query().Get("location_id") && !updated.Before(begin) && !updated.After(end) {
				matches = append(matches, p)
			}
		}
		result = map[string]any{"payments": matches}
	default:
		for _, p := range n.payments {
			if r.URL.Path == "/v2/payments/"+p["id"].(string) {
				result = map[string]any{"payment": p}
				break
			}
		}
		for id, customer := range n.customers {
			if r.URL.Path == "/v2/customers/"+id {
				result = map[string]any{"customer": customer}
				break
			}
		}
	}
	if result == nil {
		w.WriteHeader(404)
		_, _ = io.WriteString(w, `{"errors":[{"code":"NOT_FOUND"}]}`)
		return
	}
	_ = json.NewEncoder(w).Encode(result)
}

type squareFixture struct {
	pool              *pgxpool.Pool
	clock             *squareClock
	network           *squareNetwork
	client            *square.Client
	service           *service.SquareService
	status            *service.ConnectionsService
	router            http.Handler
	token, otherToken string
	tenant, other     uuid.UUID
	keyring           credentials.Keyring
	logs              *squareLog
}

func newSquareFixture(t *testing.T) *squareFixture {
	t.Helper()
	f := &squareFixture{pool: migratedPostgres(t), clock: &squareClock{time: time.Now().UTC().Truncate(time.Microsecond)}, keyring: providerTestKeyring(t), logs: &squareLog{}}
	f.network = &squareNetwork{clock: f.clock, merchant: "merchant-a", locations: []string{"location-a"}, customers: map[string]map[string]any{"customer-a": {"email_address": "private@example.test", "phone_number": "+15555550123"}}}
	server := httptest.NewServer(f.network)
	t.Cleanup(server.Close)
	target, _ := url.Parse(server.URL)
	f.client = square.NewClient(square.Options{ApplicationID: "application", ApplicationSecret: "application-secret", Environment: "sandbox", RedirectURI: "https://app.test/oauth/square/callback", HTTP: &http.Client{Transport: squareTransport{target}}, Now: f.clock.Now, Sleep: func(ctx context.Context, _ time.Duration) error { return ctx.Err() }})
	f.reconstruct()
	f.buildRouter(t)
	return f
}
func (f *squareFixture) buildRouter(t *testing.T) {
	t.Helper()
	key := integrationRSAKey(t)
	source := &integrationSigningKeySource{keys: map[string]*clerk.JSONWebKey{"trusted": integrationPublicJWK("trusted", key)}}
	verifier := auth.NewClerkVerifierWithSource(source, integrationClock{}, time.Hour)
	directory := &organizationDirectoryStub{names: map[string]string{"org_square": "Square tenant", "org_other_square": "Other tenant"}}
	authentication := authmiddleware.NewAuthentication(verifier, service.NewIdentityService(store.NewIdentityStore(f.pool), directory))
	squareHandler := handler.NewSquare(f.service)
	static := t.TempDir()
	if err := os.WriteFile(filepath.Join(static, "index.html"), []byte("shell"), 0600); err != nil {
		t.Fatal(err)
	}
	router, err := httpapi.New(f.pool, static, slog.New(slog.NewJSONHandler(f.logs, nil)), &httpapi.ProtectedRoutes{Authentication: authentication.Handle, Me: handler.NewMe(), Square: squareHandler, Connections: handler.NewConnections(f.status), ReportImports: handler.NewReportImports(service.NewReportImportService(store.NewReportingStore(f.pool), credentials.NewVault(f.keyring), f.clock.Now)), ReportingSources: handler.NewReportingSources(service.NewReportingReadService(store.NewReportingStore(f.pool), f.clock.Now)), Dashboard: handler.NewDashboard(service.NewReportingReadService(store.NewReportingStore(f.pool), f.clock.Now))}, httpapi.PublicRoutes{Square: squareHandler})
	if err != nil {
		t.Fatal(err)
	}
	f.router = router
	f.token = integrationToken(t, key, "trusted", authenticationTestTime.Add(time.Hour), "user_square", "org_square")
	f.otherToken = integrationToken(t, key, "trusted", authenticationTestTime.Add(time.Hour), "user_other_square", "org_other_square")
	me, status, err := requestMe(f.router, f.token)
	if err != nil || status != 200 {
		t.Fatalf("provision tenant: %d %v", status, err)
	}
	f.tenant = uuid.MustParse(me.Tenant.ID)
	me, status, err = requestMe(f.router, f.otherToken)
	if err != nil || status != 200 {
		t.Fatalf("provision other tenant: %d %v", status, err)
	}
	f.other = uuid.MustParse(me.Tenant.ID)
}
func (f *squareFixture) reconstruct() {
	storage := store.NewSquareStore(f.pool)
	f.service = service.NewSquareService(storage, credentials.NewVault(f.keyring), f.client, f.clock.Now)
	f.status = service.NewConnectionsService(storage, store.NewMetaConnectionStore(f.pool), f.clock.Now)
}
func (f *squareFixture) request(method, path, body, token string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	f.router.ServeHTTP(response, req)
	return response
}
func (f *squareFixture) begin(t *testing.T) (string, *http.Cookie) {
	t.Helper()
	response := f.request("POST", "/api/v1/connections/square/authorize", "{}", f.token)
	if response.Code != 200 {
		t.Fatalf("begin: %d %s", response.Code, response.Body)
	}
	var body struct {
		URL string `json:"authorization_url"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse(body.URL)
	if err != nil {
		t.Fatal(err)
	}
	if target.Host != "squareupsandbox.com" || target.Query().Get("scope") != "MERCHANT_PROFILE_READ PAYMENTS_READ CUSTOMERS_READ" {
		t.Fatalf("authorization URL: %s", target)
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatal("missing cookie")
	}
	return target.Query().Get("state"), cookies[0]
}
func (f *squareFixture) connect(t *testing.T) {
	t.Helper()
	state, cookie := f.begin(t)
	response := f.request("GET", "/oauth/square/callback?state="+state+"&code=test-code", "", "", cookie)
	if response.Header().Get("Location") != "/connections?provider=square&result=connected" {
		t.Fatalf("connect: %d %s", response.Code, response.Header().Get("Location"))
	}
}
func (f *squareFixture) sync(t *testing.T) {
	t.Helper()
	if err := f.service.SyncTenant(context.Background(), f.tenant); err != nil {
		t.Fatal(err)
	}
}
func (f *squareFixture) facts(t *testing.T, id string) service.SquarePayment {
	t.Helper()
	p, err := f.service.GetPayment(context.Background(), f.tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func (f *squareFixture) activate(t *testing.T) time.Time {
	t.Helper()
	at, err := f.service.ActivateTracking(context.Background(), f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	return at
}
func squarePayment(id, location string, at time.Time, customer string) map[string]any {
	return map[string]any{"id": id, "location_id": location, "status": "COMPLETED", "updated_at": at, "created_at": at.AddDate(-2, 0, 0), "customer_id": customer, "amount_money": map[string]any{"amount": int64(10000), "currency": "USD"}, "total_money": map[string]any{"amount": int64(12000), "currency": "USD"}}
}
func expectOutcome(t *testing.T, p service.SquarePayment, state, reason string) {
	t.Helper()
	got := ""
	if p.Reason != nil {
		got = *p.Reason
	}
	if p.Eligibility != state || got != reason {
		t.Fatalf("payment %s: %s/%s, want %s/%s", p.PaymentID, p.Eligibility, got, state, reason)
	}
}
func (f *squareFixture) addPayment(p map[string]any) {
	f.network.change(func(n *squareNetwork) { n.payments = append(n.payments, p) })
}
func checkSafe(t *testing.T, text string) {
	t.Helper()
	for _, secret := range []string{"secret-access-", "secret-refresh-", "application-secret", "private@example.test", "+15555550123"} {
		if bytes.Contains([]byte(text), []byte(secret)) {
			t.Fatalf("sensitive value leaked: %s", fmt.Sprintf("%q", secret))
		}
	}
}
