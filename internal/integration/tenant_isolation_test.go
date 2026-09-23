package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/drldavis/mithril/internal/auth"
	"github.com/drldavis/mithril/internal/handler"
	"github.com/drldavis/mithril/internal/httpapi"
	authmiddleware "github.com/drldavis/mithril/internal/middleware"
	"github.com/drldavis/mithril/internal/migrations"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTenantIdentityProvisioningAndIsolationThroughHTTP(t *testing.T) {
	pool := migratedPostgres(t)

	privateKey := integrationRSAKey(t)
	keySource := &integrationSigningKeySource{keys: map[string]*clerk.JSONWebKey{
		"trusted": integrationPublicJWK("trusted", privateKey),
	}}
	directory := &organizationDirectoryStub{names: map[string]string{
		"org_concurrent": "Pineapple Carpet Cleaning",
		"org_other":      "Other Tenant",
	}}
	router := identityRouter(t, pool, keySource, directory, slog.New(slog.NewTextHandler(io.Discard, nil)))
	concurrentToken := integrationToken(t, privateKey, "trusted", authenticationTestTime.Add(time.Hour), "user_concurrent", "org_concurrent")

	const requestCount = 12
	responses := make(chan meBody, requestCount)
	errorsByRequest := make(chan error, requestCount)
	var waitGroup sync.WaitGroup
	for range requestCount {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			body, status, requestErr := requestMe(router, concurrentToken)
			if requestErr != nil {
				errorsByRequest <- requestErr
				return
			}
			if status != http.StatusOK {
				errorsByRequest <- errors.New("concurrent request did not return 200")
				return
			}
			responses <- body
		}()
	}
	waitGroup.Wait()
	close(responses)
	close(errorsByRequest)
	for requestErr := range errorsByRequest {
		t.Fatal(requestErr)
	}

	var first meBody
	for response := range responses {
		if first.User.ID == "" {
			first = response
			continue
		}
		if response != first {
			t.Fatalf("concurrent identity = %+v, want %+v", response, first)
		}
	}
	if first.User.ID == "" || first.Tenant.ID == "" || first.Tenant.Name != "Pineapple Carpet Cleaning" {
		t.Fatalf("provisioned identity = %+v", first)
	}

	steadyState, status, err := requestMe(router, concurrentToken)
	if err != nil || status != http.StatusOK || steadyState != first {
		t.Fatalf("steady-state response = %+v, status %d, error %v; want %+v", steadyState, status, err, first)
	}
	directoryCallsAfterProvisioning := directory.CallCount()
	if _, status, err := requestMe(router, concurrentToken); err != nil || status != http.StatusOK {
		t.Fatalf("second steady-state request status = %d, error = %v", status, err)
	}
	if directory.CallCount() != directoryCallsAfterProvisioning {
		t.Fatal("steady-state request called the Clerk organization directory")
	}

	unavailableDirectory := &organizationDirectoryStub{nameErr: errors.New("directory unavailable")}
	routerWithoutDirectory := identityRouter(t, pool, keySource, unavailableDirectory, slog.New(slog.NewTextHandler(io.Discard, nil)))
	secondUserToken := integrationToken(t, privateKey, "trusted", authenticationTestTime.Add(time.Hour), "user_second", "org_concurrent")
	secondUser, status, err := requestMe(routerWithoutDirectory, secondUserToken)
	if err != nil || status != http.StatusOK {
		t.Fatalf("new user in existing tenant status = %d, error = %v", status, err)
	}
	if secondUser.Tenant != first.Tenant || secondUser.User.ID == first.User.ID {
		t.Fatalf("second user response = %+v, first = %+v", secondUser, first)
	}
	if unavailableDirectory.CallCount() != 0 {
		t.Fatalf("existing tenant provisioning called unavailable directory %d times", unavailableDirectory.CallCount())
	}

	crossTenantToken := integrationToken(t, privateKey, "trusted", authenticationTestTime.Add(time.Hour), "user_concurrent", "org_other")
	_, status, err = requestMe(router, crossTenantToken)
	if err != nil {
		t.Fatalf("decode cross-tenant response: %v", err)
	}
	if status != http.StatusForbidden {
		t.Fatalf("cross-tenant status = %d, want 403", status)
	}
	afterRejection, status, err := requestMe(router, concurrentToken)
	if err != nil || status != http.StatusOK || afterRejection != first {
		t.Fatalf("original identity after rejection = %+v, status %d, error %v; want %+v", afterRejection, status, err, first)
	}

	otherTenantToken := integrationToken(t, privateKey, "trusted", authenticationTestTime.Add(time.Hour), "user_other", "org_other")
	otherTenant, status, err := requestMe(router, otherTenantToken)
	if err != nil || status != http.StatusOK {
		t.Fatalf("other tenant status = %d, error = %v", status, err)
	}
	if otherTenant.Tenant.ID == first.Tenant.ID || otherTenant.User.ID == first.User.ID || otherTenant.Tenant.Name != "Other Tenant" {
		t.Fatalf("other tenant response = %+v, first = %+v", otherTenant, first)
	}

	directory.SetSoleMembership(false)
	if _, status, err := requestMe(router, concurrentToken); err != nil || status != http.StatusForbidden {
		t.Fatalf("existing user with multiple memberships status = %d, error = %v; want 403", status, err)
	}
}

func migratedPostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := startPostgres(t)
	if err := migrations.Up(databaseURL, filepath.Join(repositoryRoot(t), "db", "migrations")); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatalf("open migrated database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func identityRouter(t *testing.T, pool *pgxpool.Pool, keySource *integrationSigningKeySource, directory service.OrganizationDirectory, logger *slog.Logger) http.Handler {
	t.Helper()
	verifier := auth.NewClerkVerifierWithSource(keySource, integrationClock{}, time.Hour)
	identityService := service.NewIdentityService(store.NewIdentityStore(pool), directory)
	authentication := authmiddleware.NewAuthentication(verifier, identityService)
	staticDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("mithril"), 0o600); err != nil {
		t.Fatalf("write frontend index: %v", err)
	}
	router, err := httpapi.New(pool, staticDir, logger, &httpapi.ProtectedRoutes{
		Authentication: authentication.Handle,
		Me:             handler.NewMe(),
	})
	if err != nil {
		t.Fatalf("build router: %v", err)
	}
	return router
}

func requestMe(router http.Handler, token string) (meBody, int, error) {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	request.Header.Set(httpapiAuthorizationHeader, "Bearer "+token)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Header().Get(echoRequestIDHeader) == "" {
		return meBody{}, response.Code, errors.New("response is missing X-Request-ID")
	}
	var body meBody
	if response.Code == http.StatusOK {
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			return meBody{}, response.Code, err
		}
	}
	return body, response.Code, nil
}
