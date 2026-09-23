package auth

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/clerk/clerk-sdk-go/v2/jwks"
	clerkjwt "github.com/clerk/clerk-sdk-go/v2/jwt"
)

const defaultSigningKeyTTL = time.Hour

var (
	ErrInvalidToken            = errors.New("invalid authentication token")
	ErrVerificationUnavailable = errors.New("authentication verification is unavailable")
	ErrSigningKeyNotFound      = errors.New("signing key not found")
)

type VerifiedSession struct {
	ClerkUserID string
	ClerkOrgID  string
}

type SigningKeySource interface {
	SigningKey(context.Context, string) (*clerk.JSONWebKey, error)
}

type Clock interface {
	Now() time.Time
}

type cachedSigningKey struct {
	key       *clerk.JSONWebKey
	expiresAt time.Time
}

type ClerkVerifier struct {
	cache     map[string]cachedSigningKey
	cacheTTL  time.Duration
	clock     Clock
	keySource SigningKeySource
	mu        sync.Mutex
}

func NewClerkVerifier(secretKey string) *ClerkVerifier {
	configuration := &clerk.ClientConfig{}
	configuration.Key = clerk.String(secretKey)
	return NewClerkVerifierWithSource(
		&clerkSigningKeySource{client: jwks.NewClient(configuration)},
		clerk.NewClock(),
		defaultSigningKeyTTL,
	)
}

func NewClerkVerifierWithSource(keySource SigningKeySource, clock Clock, cacheTTL time.Duration) *ClerkVerifier {
	return &ClerkVerifier{
		cache:     make(map[string]cachedSigningKey),
		cacheTTL:  cacheTTL,
		clock:     clock,
		keySource: keySource,
	}
}

func (verifier *ClerkVerifier) Verify(ctx context.Context, token string) (VerifiedSession, error) {
	decoded, err := clerkjwt.Decode(ctx, &clerkjwt.DecodeParams{Token: token})
	if err != nil || decoded.KeyID == "" {
		return VerifiedSession{}, ErrInvalidToken
	}

	signingKey, err := verifier.signingKey(ctx, decoded.KeyID)
	if errors.Is(err, ErrSigningKeyNotFound) {
		return VerifiedSession{}, ErrInvalidToken
	}
	if err != nil {
		return VerifiedSession{}, ErrVerificationUnavailable
	}
	claims, err := clerkjwt.Verify(ctx, &clerkjwt.VerifyParams{
		Token:  token,
		JWK:    signingKey,
		Clock:  verifier.clock,
		Leeway: 5 * time.Second,
	})
	if err != nil || claims.Subject == "" {
		return VerifiedSession{}, ErrInvalidToken
	}
	return VerifiedSession{
		ClerkUserID: claims.Subject,
		ClerkOrgID:  claims.ActiveOrganizationID,
	}, nil
}

func (verifier *ClerkVerifier) signingKey(ctx context.Context, keyID string) (*clerk.JSONWebKey, error) {
	verifier.mu.Lock()
	if cached, ok := verifier.cache[keyID]; ok && verifier.clock.Now().Before(cached.expiresAt) {
		verifier.mu.Unlock()
		return cached.key, nil
	}
	verifier.mu.Unlock()

	key, err := verifier.keySource.SigningKey(ctx, keyID)
	if err != nil {
		return nil, err
	}
	if key == nil {
		return nil, ErrSigningKeyNotFound
	}

	verifier.mu.Lock()
	defer verifier.mu.Unlock()
	if cached, ok := verifier.cache[keyID]; ok && verifier.clock.Now().Before(cached.expiresAt) {
		return cached.key, nil
	}
	verifier.cache[keyID] = cachedSigningKey{
		key:       key,
		expiresAt: verifier.clock.Now().Add(verifier.cacheTTL),
	}
	return key, nil
}

type clerkSigningKeySource struct {
	client *jwks.Client
}

func (source *clerkSigningKeySource) SigningKey(ctx context.Context, keyID string) (*clerk.JSONWebKey, error) {
	keySet, err := source.client.Get(ctx, &jwks.GetParams{})
	if err != nil {
		return nil, err
	}
	for _, key := range keySet.Keys {
		if key != nil && key.KeyID == keyID {
			return key, nil
		}
	}
	return nil, ErrSigningKeyNotFound
}
