package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/go-jose/go-jose/v3"
	josejwt "github.com/go-jose/go-jose/v3/jwt"
)

var authenticationTestTime = time.Date(2026, time.September, 23, 12, 0, 0, 0, time.UTC)

type integrationClock struct{}

func (integrationClock) Now() time.Time { return authenticationTestTime }

type integrationSigningKeySource struct {
	err  error
	keys map[string]*clerk.JSONWebKey
}

func (source *integrationSigningKeySource) SigningKeys(_ context.Context) ([]*clerk.JSONWebKey, error) {
	if source.err != nil {
		return nil, source.err
	}
	keys := make([]*clerk.JSONWebKey, 0, len(source.keys))
	for _, key := range source.keys {
		keys = append(keys, key)
	}
	return keys, nil
}

type meBody struct {
	User struct {
		ID string `json:"id"`
	} `json:"user"`
	Tenant struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"tenant"`
}

func TestAuthenticationHTTPFailuresUseSafeStableErrors(t *testing.T) {
	pool := migratedPostgres(t)
	trustedKey := integrationRSAKey(t)
	untrustedKey := integrationRSAKey(t)
	trustedSource := &integrationSigningKeySource{keys: map[string]*clerk.JSONWebKey{
		"trusted": integrationPublicJWK("trusted", trustedKey),
	}}

	tests := []struct {
		name       string
		header     string
		source     *integrationSigningKeySource
		wantCode   string
		wantStatus int
	}{
		{
			name:       "missing bearer token",
			source:     trustedSource,
			wantCode:   "unauthenticated",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "malformed bearer header",
			header:     "bearer token",
			source:     trustedSource,
			wantCode:   "unauthenticated",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "bearer header with extra whitespace",
			header:     "Bearer  token",
			source:     trustedSource,
			wantCode:   "unauthenticated",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "malformed token",
			header:     "Bearer not-a-jwt",
			source:     trustedSource,
			wantCode:   "unauthenticated",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "expired token",
			header:     "Bearer " + integrationToken(t, trustedKey, "trusted", authenticationTestTime.Add(-time.Minute), "user_expired", "org_first"),
			source:     trustedSource,
			wantCode:   "unauthenticated",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "bad signature",
			header:     "Bearer " + integrationToken(t, untrustedKey, "trusted", authenticationTestTime.Add(time.Hour), "user_bad_signature", "org_first"),
			source:     trustedSource,
			wantCode:   "unauthenticated",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "unknown signing key",
			header:     "Bearer " + integrationToken(t, trustedKey, "unknown", authenticationTestTime.Add(time.Hour), "user_unknown_key", "org_first"),
			source:     trustedSource,
			wantCode:   "unauthenticated",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "key service unavailable",
			header:     "Bearer " + integrationToken(t, trustedKey, "trusted", authenticationTestTime.Add(time.Hour), "user_unavailable", "org_first"),
			source:     &integrationSigningKeySource{err: errors.New("transport failed")},
			wantCode:   "service_unavailable",
			wantStatus: http.StatusServiceUnavailable,
		},
		{
			name:       "active organization missing",
			header:     "Bearer " + integrationToken(t, trustedKey, "trusted", authenticationTestTime.Add(time.Hour), "user_without_org", ""),
			source:     trustedSource,
			wantCode:   "forbidden",
			wantStatus: http.StatusForbidden,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, nil))
			router := identityRouter(t, pool, test.source, &organizationDirectoryStub{}, logger)

			request := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
			if test.header != "" {
				request.Header.Set(httpapiAuthorizationHeader, test.header)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", response.Code, test.wantStatus, response.Body.String())
			}
			var body struct {
				Error struct {
					Code      string `json:"code"`
					Message   string `json:"message"`
					RequestID string `json:"request_id"`
				} `json:"error"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if body.Error.Code != test.wantCode || body.Error.Message == "" || body.Error.RequestID == "" {
				t.Fatalf("error = %+v, want code %q with safe message and request ID", body.Error, test.wantCode)
			}
			if response.Header().Get(echoRequestIDHeader) != body.Error.RequestID {
				t.Fatalf("X-Request-ID = %q, body request ID = %q", response.Header().Get(echoRequestIDHeader), body.Error.RequestID)
			}
			for _, sensitiveValue := range authenticationSecrets(test.header) {
				if bytes.Contains(response.Body.Bytes(), []byte(sensitiveValue)) || bytes.Contains(logs.Bytes(), []byte(sensitiveValue)) {
					t.Fatalf("authentication failure leaked token; response=%s logs=%s", response.Body.String(), logs.String())
				}
			}
		})
	}
}

func TestAuthenticationRequiresOneOrganizationMembership(t *testing.T) {
	pool := migratedPostgres(t)
	trustedKey := integrationRSAKey(t)
	trustedSource := &integrationSigningKeySource{keys: map[string]*clerk.JSONWebKey{
		"trusted": integrationPublicJWK("trusted", trustedKey),
	}}
	token := integrationToken(t, trustedKey, "trusted", authenticationTestTime.Add(time.Hour), "user_memberships", "org_first")

	tests := []struct {
		name       string
		directory  *organizationDirectoryStub
		wantStatus int
	}{
		{
			name: "multiple memberships",
			directory: &organizationDirectoryStub{
				soleMembershipSet: true,
				soleMembership:    false,
			},
			wantStatus: http.StatusForbidden,
		},
		{
			name: "membership lookup unavailable",
			directory: &organizationDirectoryStub{
				membershipErr: errors.New("directory unavailable"),
			},
			wantStatus: http.StatusServiceUnavailable,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			router := identityRouter(
				t,
				pool,
				trustedSource,
				test.directory,
				slog.New(slog.NewTextHandler(io.Discard, nil)),
			)
			_, status, err := requestMe(router, token)
			if err != nil {
				t.Fatalf("request protected context: %v", err)
			}
			if status != test.wantStatus {
				t.Fatalf("status = %d, want %d", status, test.wantStatus)
			}
		})
	}
}

func authenticationSecrets(header string) []string {
	if header == "" {
		return nil
	}
	secrets := []string{header}
	if token := strings.TrimPrefix(header, "Bearer "); token != header {
		secrets = append(secrets, token)
	}
	return secrets
}

const (
	echoRequestIDHeader        = "X-Request-ID"
	httpapiAuthorizationHeader = "Authorization"
)

func integrationRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	return privateKey
}

func integrationPublicJWK(keyID string, privateKey *rsa.PrivateKey) *clerk.JSONWebKey {
	return &clerk.JSONWebKey{
		Key:       &privateKey.PublicKey,
		KeyID:     keyID,
		Algorithm: string(jose.RS256),
		Use:       "sig",
	}
}

func integrationToken(t *testing.T, privateKey *rsa.PrivateKey, keyID string, expiresAt time.Time, userID, organizationID string) string {
	t.Helper()
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: privateKey},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", keyID),
	)
	if err != nil {
		t.Fatalf("create JWT signer: %v", err)
	}
	token, err := josejwt.Signed(signer).
		Claims(josejwt.Claims{
			Issuer:  "https://clerk.example.test",
			Subject: userID,
			Expiry:  josejwt.NewNumericDate(expiresAt),
		}).
		Claims(map[string]any{
			"v": 2,
			"o": map[string]any{"id": organizationID},
		}).
		CompactSerialize()
	if err != nil {
		t.Fatalf("sign JWT: %v", err)
	}
	return token
}

type organizationDirectoryStub struct {
	membershipErr     error
	mu                sync.Mutex
	nameCalls         int
	nameErr           error
	names             map[string]string
	soleMembershipSet bool
	soleMembership    bool
}

func (directory *organizationDirectoryStub) HasSoleOrganizationMembership(_ context.Context, _, _ string) (bool, error) {
	directory.mu.Lock()
	defer directory.mu.Unlock()
	if directory.membershipErr != nil {
		return false, directory.membershipErr
	}
	if directory.soleMembershipSet {
		return directory.soleMembership, nil
	}
	return true, nil
}

func (directory *organizationDirectoryStub) OrganizationName(_ context.Context, organizationID string) (string, error) {
	directory.mu.Lock()
	defer directory.mu.Unlock()
	directory.nameCalls++
	if directory.nameErr != nil {
		return "", directory.nameErr
	}
	return directory.names[organizationID], nil
}

func (directory *organizationDirectoryStub) CallCount() int {
	directory.mu.Lock()
	defer directory.mu.Unlock()
	return directory.nameCalls
}

func (directory *organizationDirectoryStub) SetSoleMembership(hasSoleMembership bool) {
	directory.mu.Lock()
	defer directory.mu.Unlock()
	directory.soleMembershipSet = true
	directory.soleMembership = hasSoleMembership
}
