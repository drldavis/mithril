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

const (
	defaultSigningKeyTTL = time.Hour
	// Per verifier, even unknown key IDs and failed requests can trigger at most
	// one refresh per minute. Newly rotated keys may take a minute to be recognized.
	signingKeyRefreshInterval = time.Minute
	signingKeyRefreshTimeout  = 5 * time.Second
)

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
	SigningKeys(context.Context) ([]*clerk.JSONWebKey, error)
}

type Clock interface {
	Now() time.Time
}

type ClerkVerifier struct {
	cache       map[string]*clerk.JSONWebKey
	expiresAt   time.Time
	nextRefresh time.Time
	refreshDone chan struct{}
	refreshErr  error
	cacheTTL    time.Duration
	clock       Clock
	keySource   SigningKeySource
	mu          sync.Mutex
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
		cache:     make(map[string]*clerk.JSONWebKey),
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
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		verifier.mu.Lock()
		now := verifier.clock.Now()
		if key := verifier.cache[keyID]; key != nil && now.Before(verifier.expiresAt) {
			verifier.mu.Unlock()
			return key, nil
		}
		if verifier.refreshDone == nil {
			if now.Before(verifier.nextRefresh) {
				err := verifier.refreshErr
				if err == nil {
					err = ErrSigningKeyNotFound
					if !now.Before(verifier.expiresAt) {
						err = ErrVerificationUnavailable
					}
				}
				verifier.mu.Unlock()
				return nil, err
			}
			verifier.refreshDone = make(chan struct{})
			// A canceled caller must not cancel the refresh shared by other callers.
			// The independent timeout bounds work even if every waiter disconnects.
			refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), signingKeyRefreshTimeout)
			go verifier.refreshSigningKeys(refreshCtx, cancel)
		}
		done := verifier.refreshDone
		verifier.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-done:
		}
	}
}

func (verifier *ClerkVerifier) refreshSigningKeys(ctx context.Context, cancel context.CancelFunc) {
	defer cancel()
	keys, err := verifier.keySource.SigningKeys(ctx)
	verifier.mu.Lock()
	defer verifier.mu.Unlock()
	now := verifier.clock.Now()
	if err == nil {
		// Replace the complete snapshot so removed keys do not remain trusted.
		verifier.cache = make(map[string]*clerk.JSONWebKey, len(keys))
		for _, key := range keys {
			if key != nil && key.KeyID != "" {
				verifier.cache[key.KeyID] = key
			}
		}
		verifier.expiresAt = now.Add(verifier.cacheTTL)
	}
	verifier.refreshErr = err
	verifier.nextRefresh = now.Add(signingKeyRefreshInterval)
	close(verifier.refreshDone)
	verifier.refreshDone = nil
}

type clerkSigningKeySource struct {
	client *jwks.Client
}

func (source *clerkSigningKeySource) SigningKeys(ctx context.Context) ([]*clerk.JSONWebKey, error) {
	keySet, err := source.client.Get(ctx, &jwks.GetParams{})
	if err != nil {
		return nil, err
	}
	return keySet.Keys, nil
}
