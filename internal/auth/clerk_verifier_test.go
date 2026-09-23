package auth_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"
	"time"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/drldavis/mithril/internal/auth"
	"github.com/go-jose/go-jose/v3"
	josejwt "github.com/go-jose/go-jose/v3/jwt"
)

type signingKeySource struct {
	calls  int
	err    error
	keys   map[string]*clerk.JSONWebKey
	lookup func(context.Context, string) (*clerk.JSONWebKey, error)
}

func (source *signingKeySource) SigningKey(ctx context.Context, keyID string) (*clerk.JSONWebKey, error) {
	source.calls++
	if source.lookup != nil {
		return source.lookup(ctx, keyID)
	}
	if source.err != nil {
		return nil, source.err
	}
	return source.keys[keyID], nil
}

func TestClerkVerifierDoesNotBlockCachedKeysDuringAnotherKeyLookup(t *testing.T) {
	now := time.Date(2026, time.September, 23, 12, 0, 0, 0, time.UTC)
	privateKey := generateRSAKey(t)
	lookupStarted := make(chan struct{})
	releaseLookup := make(chan struct{})
	source := &signingKeySource{}
	source.lookup = func(ctx context.Context, keyID string) (*clerk.JSONWebKey, error) {
		if keyID == "trusted" {
			return publicJWK("trusted", privateKey), nil
		}
		close(lookupStarted)
		select {
		case <-releaseLookup:
			return nil, auth.ErrSigningKeyNotFound
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	verifier := auth.NewClerkVerifierWithSource(source, &testClock{now: now}, time.Hour)
	trustedToken := signedToken(t, privateKey, "trusted", now.Add(time.Hour), "user_123", "org_123")
	unknownToken := signedToken(t, privateKey, "unknown", now.Add(time.Hour), "user_123", "org_123")
	if _, err := verifier.Verify(context.Background(), trustedToken); err != nil {
		t.Fatalf("prime cached key: %v", err)
	}

	unknownResult := make(chan error, 1)
	go func() {
		_, err := verifier.Verify(context.Background(), unknownToken)
		unknownResult <- err
	}()
	<-lookupStarted

	cachedResult := make(chan error, 1)
	go func() {
		_, err := verifier.Verify(context.Background(), trustedToken)
		cachedResult <- err
	}()
	select {
	case err := <-cachedResult:
		if err != nil {
			t.Fatalf("verify cached key: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cached-key verification blocked on an unrelated key lookup")
	}

	close(releaseLookup)
	if err := <-unknownResult; !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("unknown-key Verify() error = %v, want ErrInvalidToken", err)
	}
}

type testClock struct{ now time.Time }

func (clock *testClock) Now() time.Time { return clock.now }

func TestClerkVerifierAcceptsValidSessionAndRejectsInvalidTokens(t *testing.T) {
	now := time.Date(2026, time.September, 23, 12, 0, 0, 0, time.UTC)
	trustedKey := generateRSAKey(t)
	untrustedKey := generateRSAKey(t)
	source := &signingKeySource{keys: map[string]*clerk.JSONWebKey{
		"trusted": publicJWK("trusted", trustedKey),
	}}
	verifier := auth.NewClerkVerifierWithSource(source, &testClock{now: now}, time.Hour)

	tests := []struct {
		name  string
		token string
		want  auth.VerifiedSession
	}{
		{
			name:  "valid",
			token: signedToken(t, trustedKey, "trusted", now.Add(time.Hour), "user_123", "org_123"),
			want:  auth.VerifiedSession{ClerkUserID: "user_123", ClerkOrgID: "org_123"},
		},
		{
			name:  "expired",
			token: signedToken(t, trustedKey, "trusted", now.Add(-time.Minute), "user_123", "org_123"),
		},
		{
			name:  "bad signature",
			token: signedToken(t, untrustedKey, "trusted", now.Add(time.Hour), "user_123", "org_123"),
		},
		{
			name:  "missing subject",
			token: signedToken(t, trustedKey, "trusted", now.Add(time.Hour), "", "org_123"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			verified, err := verifier.Verify(context.Background(), test.token)
			if test.name == "valid" {
				if err != nil {
					t.Fatalf("Verify() error = %v", err)
				}
				if verified != test.want {
					t.Fatalf("Verify() = %+v, want %+v", verified, test.want)
				}
				return
			}
			if !errors.Is(err, auth.ErrInvalidToken) {
				t.Fatalf("Verify() error = %v, want ErrInvalidToken", err)
			}
		})
	}
}

func TestClerkVerifierClassifiesKeyLookupFailures(t *testing.T) {
	now := time.Date(2026, time.September, 23, 12, 0, 0, 0, time.UTC)
	privateKey := generateRSAKey(t)
	token := signedToken(t, privateKey, "new-key", now.Add(time.Hour), "user_123", "org_123")

	tests := []struct {
		name    string
		source  *signingKeySource
		wantErr error
	}{
		{
			name:    "unknown key",
			source:  &signingKeySource{keys: map[string]*clerk.JSONWebKey{}},
			wantErr: auth.ErrInvalidToken,
		},
		{
			name:    "transport failure",
			source:  &signingKeySource{err: errors.New("clerk unavailable")},
			wantErr: auth.ErrVerificationUnavailable,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			verifier := auth.NewClerkVerifierWithSource(test.source, &testClock{now: now}, time.Hour)
			_, err := verifier.Verify(context.Background(), token)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("Verify() error = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestClerkVerifierRejectsMalformedTokenWithoutLookingUpAKey(t *testing.T) {
	source := &signingKeySource{}
	verifier := auth.NewClerkVerifierWithSource(source, &testClock{now: time.Now()}, time.Hour)

	_, err := verifier.Verify(context.Background(), "not-a-jwt")
	if !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("Verify() error = %v, want ErrInvalidToken", err)
	}
	if source.calls != 0 {
		t.Fatalf("SigningKey() calls = %d, want 0", source.calls)
	}
}

func TestClerkVerifierCachesSigningKeyUntilTTLExpires(t *testing.T) {
	now := time.Date(2026, time.September, 23, 12, 0, 0, 0, time.UTC)
	clock := &testClock{now: now}
	privateKey := generateRSAKey(t)
	source := &signingKeySource{keys: map[string]*clerk.JSONWebKey{
		"trusted": publicJWK("trusted", privateKey),
	}}
	verifier := auth.NewClerkVerifierWithSource(source, clock, time.Hour)
	token := signedToken(t, privateKey, "trusted", now.Add(3*time.Hour), "user_123", "org_123")

	for range 2 {
		if _, err := verifier.Verify(context.Background(), token); err != nil {
			t.Fatalf("Verify() error = %v", err)
		}
	}
	if source.calls != 1 {
		t.Fatalf("SigningKey() calls = %d, want 1", source.calls)
	}

	clock.now = now.Add(time.Hour)
	if _, err := verifier.Verify(context.Background(), token); err != nil {
		t.Fatalf("Verify() after cache expiry error = %v", err)
	}
	if source.calls != 2 {
		t.Fatalf("SigningKey() calls = %d, want 2", source.calls)
	}
}

func generateRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	return privateKey
}

func publicJWK(keyID string, privateKey *rsa.PrivateKey) *clerk.JSONWebKey {
	return &clerk.JSONWebKey{
		Key:       &privateKey.PublicKey,
		KeyID:     keyID,
		Algorithm: string(jose.RS256),
		Use:       "sig",
	}
}

func signedToken(t *testing.T, privateKey *rsa.PrivateKey, keyID string, expiresAt time.Time, userID, organizationID string) string {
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
