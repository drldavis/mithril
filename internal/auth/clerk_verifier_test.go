package auth_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/drldavis/mithril/internal/auth"
	"github.com/go-jose/go-jose/v3"
	josejwt "github.com/go-jose/go-jose/v3/jwt"
)

type signingKeySource struct {
	calls atomic.Int64
	err   error
	keys  map[string]*clerk.JSONWebKey
	fetch func(context.Context) ([]*clerk.JSONWebKey, error)
}

func (source *signingKeySource) SigningKeys(ctx context.Context) ([]*clerk.JSONWebKey, error) {
	source.calls.Add(1)
	if source.fetch != nil {
		return source.fetch(ctx)
	}
	if source.err != nil {
		return nil, source.err
	}
	keys := make([]*clerk.JSONWebKey, 0, len(source.keys))
	for _, key := range source.keys {
		keys = append(keys, key)
	}
	return keys, nil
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
	if source.calls.Load() != 0 {
		t.Fatalf("SigningKey() calls = %d, want 0", source.calls.Load())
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
	if source.calls.Load() != 1 {
		t.Fatalf("SigningKey() calls = %d, want 1", source.calls.Load())
	}

	clock.now = now.Add(time.Hour)
	if _, err := verifier.Verify(context.Background(), token); err != nil {
		t.Fatalf("Verify() after cache expiry error = %v", err)
	}
	if source.calls.Load() != 2 {
		t.Fatalf("SigningKey() calls = %d, want 2", source.calls.Load())
	}
}

func TestClerkVerifierBoundsUnknownKeyRefreshes(t *testing.T) {
	now := time.Date(2026, time.September, 23, 12, 0, 0, 0, time.UTC)
	key := generateRSAKey(t)
	source := &signingKeySource{keys: map[string]*clerk.JSONWebKey{"trusted": publicJWK("trusted", key)}}
	verifier := auth.NewClerkVerifierWithSource(source, &testClock{now: now}, time.Hour)
	for i := range 12 {
		token := signedToken(t, key, fmt.Sprintf("unknown-%d", i/2), now.Add(time.Hour), "user_123", "org_123")
		if _, err := verifier.Verify(context.Background(), token); !errors.Is(err, auth.ErrInvalidToken) {
			t.Fatalf("Verify() = %v, want invalid token", err)
		}
	}
	if source.calls.Load() != 1 {
		t.Fatalf("provider requests = %d, want 1", source.calls.Load())
	}
}

func TestClerkVerifierCachesCompleteKeysetAndRefreshesRotation(t *testing.T) {
	now := time.Now()
	clock := &testClock{now: now}
	key := generateRSAKey(t)
	source := &signingKeySource{keys: map[string]*clerk.JSONWebKey{
		"first": publicJWK("first", key), "second": publicJWK("second", key),
	}}
	verifier := auth.NewClerkVerifierWithSource(source, clock, time.Hour)
	verify := func(id string, want error) {
		t.Helper()
		token := signedToken(t, key, id, now.Add(3*time.Hour), "user", "org")
		if _, err := verifier.Verify(context.Background(), token); !errors.Is(err, want) {
			t.Fatalf("Verify(%s) = %v, want %v", id, err, want)
		}
	}
	verify("first", nil)
	verify("second", nil)
	if source.calls.Load() != 1 {
		t.Fatalf("provider requests = %d, want 1", source.calls.Load())
	}
	source.keys = map[string]*clerk.JSONWebKey{"rotated": publicJWK("rotated", key)}
	clock.now = now.Add(59 * time.Second)
	verify("rotated", auth.ErrInvalidToken)
	if source.calls.Load() != 1 {
		t.Fatal("rotation refreshed before cooldown")
	}
	clock.now = now.Add(time.Minute)
	verify("rotated", nil)
	verify("first", auth.ErrInvalidToken)
	if source.calls.Load() != 2 {
		t.Fatalf("provider requests = %d, want 2", source.calls.Load())
	}
}

func TestClerkVerifierBoundsProviderFailureRetries(t *testing.T) {
	now := time.Now()
	clock := &testClock{now: now}
	key := generateRSAKey(t)
	source := &signingKeySource{err: errors.New("provider offline")}
	verifier := auth.NewClerkVerifierWithSource(source, clock, time.Hour)
	token := signedToken(t, key, "trusted", now.Add(time.Hour), "user", "org")
	for range 10 {
		if _, err := verifier.Verify(context.Background(), token); !errors.Is(err, auth.ErrVerificationUnavailable) {
			t.Fatalf("Verify() = %v", err)
		}
	}
	if source.calls.Load() != 1 {
		t.Fatalf("provider requests = %d, want 1", source.calls.Load())
	}
	clock.now = now.Add(time.Minute)
	source.err = nil
	source.keys = map[string]*clerk.JSONWebKey{"trusted": publicJWK("trusted", key)}
	if _, err := verifier.Verify(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	if source.calls.Load() != 2 {
		t.Fatalf("provider requests = %d, want 2", source.calls.Load())
	}
}

func TestClerkVerifierSharesRefreshDespiteCallerCancellation(t *testing.T) {
	now := time.Now()
	key := generateRSAKey(t)
	started := make(chan struct{})
	release := make(chan struct{})
	source := &signingKeySource{fetch: func(ctx context.Context) ([]*clerk.JSONWebKey, error) {
		close(started)
		select {
		case <-release:
			return []*clerk.JSONWebKey{publicJWK("trusted", key)}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}
	verifier := auth.NewClerkVerifierWithSource(source, &testClock{now: now}, time.Hour)
	token := signedToken(t, key, "trusted", now.Add(time.Hour), "user", "org")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	leader := make(chan error, 1)
	go func() { _, err := verifier.Verify(ctx, token); leader <- err }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("refresh did not start")
	}
	cancel()
	select {
	case err := <-leader:
		if !errors.Is(err, auth.ErrVerificationUnavailable) {
			t.Fatalf("canceled Verify() = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled caller blocked")
	}
	results := make(chan error, 20)
	for i := range 20 {
		unknown := signedToken(t, key, fmt.Sprintf("unknown-%d", i), now.Add(time.Hour), "user", "org")
		go func() {
			waiterCtx, cancelWaiter := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancelWaiter()
			_, err := verifier.Verify(waiterCtx, unknown)
			results <- err
		}()
	}
	for range 20 {
		if err := <-results; !errors.Is(err, auth.ErrVerificationUnavailable) {
			t.Fatalf("canceled waiter = %v", err)
		}
	}
	if source.calls.Load() != 1 {
		t.Fatalf("concurrent provider requests = %d, want 1", source.calls.Load())
	}
	for range 20 {
		go func() { _, err := verifier.Verify(context.Background(), token); results <- err }()
	}
	close(release)
	for range 20 {
		if err := <-results; err != nil {
			t.Fatalf("shared Verify() = %v", err)
		}
	}
	if source.calls.Load() != 1 {
		t.Fatalf("provider requests = %d, want 1", source.calls.Load())
	}
}

func TestClerkVerifierDoesNotBlockCachedKeysDuringRefresh(t *testing.T) {
	now := time.Now()
	clock := &testClock{now: now}
	key := generateRSAKey(t)
	source := &signingKeySource{keys: map[string]*clerk.JSONWebKey{"trusted": publicJWK("trusted", key)}}
	verifier := auth.NewClerkVerifierWithSource(source, clock, time.Hour)
	trusted := signedToken(t, key, "trusted", now.Add(time.Hour), "user", "org")
	if _, err := verifier.Verify(context.Background(), trusted); err != nil {
		t.Fatal(err)
	}
	clock.now = now.Add(time.Minute)
	started, release := make(chan struct{}), make(chan struct{})
	source.fetch = func(ctx context.Context) ([]*clerk.JSONWebKey, error) {
		close(started)
		select {
		case <-release:
			return nil, errors.New("provider offline")
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	unknown := signedToken(t, key, "unknown", now.Add(time.Hour), "user", "org")
	result := make(chan error, 1)
	go func() { _, err := verifier.Verify(context.Background(), unknown); result <- err }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("refresh did not start")
	}
	cached := make(chan error, 1)
	go func() { _, err := verifier.Verify(context.Background(), trusted); cached <- err }()
	select {
	case err := <-cached:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cached verification blocked")
	}
	close(release)
	if err := <-result; !errors.Is(err, auth.ErrVerificationUnavailable) {
		t.Fatalf("refresh failure = %v", err)
	}
	if _, err := verifier.Verify(context.Background(), trusted); err != nil {
		t.Fatalf("cached key after failed refresh: %v", err)
	}
}

func TestClerkVerifierTimesOutRefreshAndBoundsRetries(t *testing.T) {
	now := time.Now()
	key := generateRSAKey(t)
	source := &signingKeySource{fetch: func(ctx context.Context) ([]*clerk.JSONWebKey, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}
	verifier := auth.NewClerkVerifierWithSource(source, &testClock{now: now}, time.Hour)
	token := signedToken(t, key, "trusted", now.Add(time.Hour), "user", "org")
	result := make(chan error, 1)
	go func() { _, err := verifier.Verify(context.Background(), token); result <- err }()
	select {
	case err := <-result:
		if !errors.Is(err, auth.ErrVerificationUnavailable) {
			t.Fatalf("timed out Verify() = %v", err)
		}
	case <-time.After(7 * time.Second):
		t.Fatal("refresh exceeded five-second timeout")
	}
	if _, err := verifier.Verify(context.Background(), token); !errors.Is(err, auth.ErrVerificationUnavailable) {
		t.Fatalf("retry Verify() = %v", err)
	}
	if source.calls.Load() != 1 {
		t.Fatalf("provider requests = %d, want 1", source.calls.Load())
	}
}

func TestClerkVerifierRejectsExpiredCachedKeyDuringProviderFailure(t *testing.T) {
	now := time.Now()
	clock := &testClock{now: now}
	key := generateRSAKey(t)
	source := &signingKeySource{keys: map[string]*clerk.JSONWebKey{"trusted": publicJWK("trusted", key)}}
	verifier := auth.NewClerkVerifierWithSource(source, clock, time.Hour)
	token := signedToken(t, key, "trusted", now.Add(3*time.Hour), "user", "org")
	if _, err := verifier.Verify(context.Background(), token); err != nil {
		t.Fatal(err)
	}
	clock.now = now.Add(time.Hour)
	source.err = errors.New("provider offline")
	for range 2 {
		if _, err := verifier.Verify(context.Background(), token); !errors.Is(err, auth.ErrVerificationUnavailable) {
			t.Fatalf("expired cached Verify() = %v", err)
		}
	}
	if source.calls.Load() != 2 {
		t.Fatalf("provider requests = %d, want 2", source.calls.Load())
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
