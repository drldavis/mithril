package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/httpapi"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type providerTestCredential struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

func TestProviderCredentialsRemainEncryptedAndTenantScoped(t *testing.T) {
	ctx := context.Background()
	pool := migratedPostgres(t)
	keyring := providerTestKeyring(t)
	credentialService := newProviderCredentialService(pool, keyring)

	firstTenantID := insertProviderTenant(t, pool, "org_provider_first", "First Provider Tenant")
	secondTenantID := insertProviderTenant(t, pool, "org_provider_second", "Second Provider Tenant")
	thirdTenantID := insertProviderTenant(t, pool, "org_provider_third", "Third Provider Tenant")
	externalAccountID := "square-account-first"
	expiresAt := time.Date(2026, time.October, 1, 12, 0, 0, 0, time.UTC)
	firstSquare := providerTestCredential{
		AccessToken:  "square-access-plaintext",
		RefreshToken: "square-refresh-plaintext",
	}

	if err := credentialService.Save(ctx, service.SaveProviderCredentials{
		TenantID:          firstTenantID,
		Provider:          service.ProviderSquare,
		ExternalAccountID: &externalAccountID,
		Credential:        firstSquare,
		ExpiresAt:         &expiresAt,
	}); err != nil {
		t.Fatalf("Save() first Square credential error = %v", err)
	}
	if err := credentialService.Save(ctx, service.SaveProviderCredentials{
		TenantID:   firstTenantID,
		Provider:   service.ProviderSquare,
		Credential: nil,
	}); !errors.Is(err, credentials.ErrInvalidCredential) {
		t.Fatalf("Save() null credential error = %v, want ErrInvalidCredential", err)
	}

	var ciphertext, nonce []byte
	var keyVersion string
	err := pool.QueryRow(ctx, `
		SELECT credentials_ciphertext, credentials_nonce, encryption_key_version
		FROM provider_connections
		WHERE tenant_id = $1 AND provider = 'square'
	`, firstTenantID).Scan(&ciphertext, &nonce, &keyVersion)
	if err != nil {
		t.Fatalf("inspect encrypted provider row: %v", err)
	}
	for _, plaintext := range []string{firstSquare.AccessToken, firstSquare.RefreshToken} {
		if bytes.Contains(ciphertext, []byte(plaintext)) || bytes.Contains(nonce, []byte(plaintext)) || bytes.Contains([]byte(keyVersion), []byte(plaintext)) {
			t.Fatalf("persisted provider row contains plaintext credential %q", plaintext)
		}
	}

	reconstructedService := newProviderCredentialService(pool, keyring)
	var loadedSquare providerTestCredential
	metadata, err := reconstructedService.Load(ctx, firstTenantID, service.ProviderSquare, &loadedSquare)
	if err != nil {
		t.Fatalf("Load() after service reconstruction error = %v", err)
	}
	if loadedSquare != firstSquare {
		t.Fatalf("Load() = %+v, want %+v", loadedSquare, firstSquare)
	}
	if metadata.ExternalAccountID == nil || *metadata.ExternalAccountID != externalAccountID {
		t.Fatalf("Load() external account = %v, want %q", metadata.ExternalAccountID, externalAccountID)
	}
	if metadata.ExpiresAt == nil || !metadata.ExpiresAt.Equal(expiresAt) {
		t.Fatalf("Load() expiry = %v, want %v", metadata.ExpiresAt, expiresAt)
	}

	firstMeta := providerTestCredential{AccessToken: "meta-access-first", RefreshToken: "meta-refresh-first"}
	secondSquare := providerTestCredential{AccessToken: "square-access-second", RefreshToken: "square-refresh-second"}
	for _, input := range []service.SaveProviderCredentials{
		{TenantID: firstTenantID, Provider: service.ProviderMeta, Credential: firstMeta},
		{TenantID: secondTenantID, Provider: service.ProviderSquare, Credential: secondSquare},
	} {
		if err := reconstructedService.Save(ctx, input); err != nil {
			t.Fatalf("Save() isolated credential error = %v", err)
		}
	}

	assertProviderCredential(t, reconstructedService, firstTenantID, service.ProviderSquare, firstSquare)
	assertProviderCredential(t, reconstructedService, firstTenantID, service.ProviderMeta, firstMeta)
	assertProviderCredential(t, reconstructedService, secondTenantID, service.ProviderSquare, secondSquare)

	var unavailable providerTestCredential
	_, err = reconstructedService.Load(ctx, thirdTenantID, service.ProviderSquare, &unavailable)
	if !errors.Is(err, service.ErrProviderCredentialsNotFound) {
		t.Fatalf("Load() another tenant error = %v, want ErrProviderCredentialsNotFound", err)
	}
	if err := reconstructedService.Disconnect(ctx, thirdTenantID, service.ProviderMeta); !errors.Is(err, service.ErrProviderCredentialsNotFound) {
		t.Fatalf("Disconnect() absent provider error = %v, want ErrProviderCredentialsNotFound", err)
	}

	if err := reconstructedService.Disconnect(ctx, firstTenantID, service.ProviderMeta); err != nil {
		t.Fatalf("Disconnect() error = %v", err)
	}
	_, err = reconstructedService.Load(ctx, firstTenantID, service.ProviderMeta, &unavailable)
	if !errors.Is(err, service.ErrProviderCredentialsNotFound) {
		t.Fatalf("Load() disconnected provider error = %v, want ErrProviderCredentialsNotFound", err)
	}
	assertProviderCredential(t, reconstructedService, firstTenantID, service.ProviderSquare, firstSquare)
	assertProviderCredentialsAbsentFromHTTPAndLogs(t, pool, firstSquare)
}

func assertProviderCredentialsAbsentFromHTTPAndLogs(
	t *testing.T,
	pool *pgxpool.Pool,
	credential providerTestCredential,
) {
	t.Helper()
	staticDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("mithril"), 0o600); err != nil {
		t.Fatalf("write frontend index: %v", err)
	}
	var logs bytes.Buffer
	router, err := httpapi.New(pool, staticDir, slog.New(slog.NewJSONHandler(&logs, nil)), nil)
	if err != nil {
		t.Fatalf("build router: %v", err)
	}
	requestBody := fmt.Sprintf(`{"access_token":%q,"refresh_token":%q}`, credential.AccessToken, credential.RefreshToken)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/provider-credentials", bytes.NewBufferString(requestBody))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("provider credential route status = %d, want 404", response.Code)
	}
	for _, plaintext := range []string{credential.AccessToken, credential.RefreshToken} {
		if bytes.Contains(response.Body.Bytes(), []byte(plaintext)) || bytes.Contains(logs.Bytes(), []byte(plaintext)) {
			t.Fatalf("provider credential %q appeared in API response or captured logs", plaintext)
		}
	}
}

func newProviderCredentialService(pool *pgxpool.Pool, keyring credentials.Keyring) *service.ProviderCredentialService {
	return service.NewProviderCredentialService(
		store.NewProviderConnectionStore(pool),
		credentials.NewVault(keyring),
	)
}

func providerTestKeyring(t *testing.T) credentials.Keyring {
	t.Helper()
	encodedKey := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	keyring, err := credentials.ParseKeyring("v1", fmt.Sprintf(`{"v1":%q}`, encodedKey))
	if err != nil {
		t.Fatalf("ParseKeyring() error = %v", err)
	}
	return keyring
}

func insertProviderTenant(t *testing.T, pool *pgxpool.Pool, clerkOrgID, name string) uuid.UUID {
	t.Helper()
	var tenantID uuid.UUID
	if err := pool.QueryRow(context.Background(), `
		INSERT INTO tenants (clerk_org_id, name)
		VALUES ($1, $2)
		RETURNING id
	`, clerkOrgID, name).Scan(&tenantID); err != nil {
		t.Fatalf("insert provider tenant: %v", err)
	}
	return tenantID
}

func assertProviderCredential(
	t *testing.T,
	credentialService *service.ProviderCredentialService,
	tenantID uuid.UUID,
	provider service.Provider,
	want providerTestCredential,
) {
	t.Helper()
	var got providerTestCredential
	if _, err := credentialService.Load(context.Background(), tenantID, provider, &got); err != nil {
		t.Fatalf("Load(%s) error = %v", provider, err)
	}
	if got != want {
		t.Fatalf("Load(%s) = %+v, want %+v", provider, got, want)
	}
}
