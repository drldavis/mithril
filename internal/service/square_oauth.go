package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/drldavis/mithril/internal/square"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

type squareCredential struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ObtainedAt   time.Time `json:"obtained_at"`
}

type SquareAuthorization struct {
	State, URL string
	Secure     bool
}

func (s *SquareService) BeginAuthorization(ctx context.Context, tenant uuid.UUID) (SquareAuthorization, error) {
	if s.client == nil {
		return SquareAuthorization{}, ErrSquareUnavailable
	}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return SquareAuthorization{}, ErrSquareUnavailable
	}
	state := base64.RawURLEncoding.EncodeToString(nonce[:])
	hash := sha256.Sum256([]byte(state))
	if err := s.store.CreateAttempt(ctx, hash[:], tenant, s.now().Add(15*time.Minute)); err != nil {
		return SquareAuthorization{}, err
	}
	return SquareAuthorization{State: state, URL: s.client.AuthorizationURL(state), Secure: s.client.SecureCookie()}, nil
}

func (s *SquareService) SecureCookie() bool { return s.client != nil && s.client.SecureCookie() }

func (s *SquareService) CompleteAuthorization(ctx context.Context, state, code string, denied bool) error {
	if s.client == nil {
		return ErrSquareUnavailable
	}
	hash := sha256.Sum256([]byte(state))
	tenant, err := s.store.ConsumeAttempt(ctx, hash[:], s.now())
	if err != nil {
		return ErrSquareAuthorization
	}
	if denied || code == "" {
		return ErrSquareAuthorization
	}
	return s.store.WithTenantSession(ctx, tenant, true, func(session *store.SquareSession) error {
		connection, err := session.Connection(ctx)
		if err != nil && !errors.Is(err, store.ErrSquareNotFound) {
			return err
		}
		token, err := s.client.ExchangeCode(ctx, code)
		if err != nil {
			return ErrSquareAuthorization
		}
		if connection.MerchantID != nil && *connection.MerchantID != token.MerchantID {
			return ErrSquareAuthorization
		}
		return s.saveToken(ctx, session, tenant, token)
	})
}

func (s *SquareService) saveToken(ctx context.Context, session *store.SquareSession, tenant uuid.UUID, token square.Token) error {
	credential := squareCredential{AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, ObtainedAt: s.now().UTC()}
	return NewProviderCredentialService(session.Credentials(), s.vault).Save(ctx, SaveProviderCredentials{TenantID: tenant, Provider: ProviderSquare, ExternalAccountID: &token.MerchantID, ExpiresAt: &token.ExpiresAt, Credential: credential})
}

type squareAccess struct {
	service    *SquareService
	session    *store.SquareSession
	tenant     uuid.UUID
	credential squareCredential
	merchant   string
}

func (s *SquareService) access(ctx context.Context, session *store.SquareSession, tenant uuid.UUID) (*squareAccess, error) {
	if s.client == nil {
		return nil, ErrSquareUnavailable
	}
	connection, err := session.Connection(ctx)
	if errors.Is(err, store.ErrSquareNotFound) {
		return nil, ErrSquareNotReady
	}
	if err != nil {
		return nil, err
	}
	if connection.Status != "connected" || connection.MerchantID == nil {
		return nil, ErrSquareNotReady
	}
	access := &squareAccess{service: s, session: session, tenant: tenant, merchant: *connection.MerchantID}
	metadata, err := NewProviderCredentialService(session.Credentials(), s.vault).Load(ctx, tenant, ProviderSquare, &access.credential)
	if err != nil {
		return nil, ErrSquareUnavailable
	}
	if access.credential.AccessToken == "" || access.credential.RefreshToken == "" {
		return nil, ErrSquareUnavailable
	}
	if access.credential.ObtainedAt.IsZero() || !s.now().Before(access.credential.ObtainedAt.Add(6*24*time.Hour)) || metadata.ExpiresAt == nil || !s.now().Before(*metadata.ExpiresAt) {
		if err := access.refresh(ctx); err != nil {
			return nil, err
		}
	}
	return access, nil
}

func (a *squareAccess) reject(ctx context.Context) error {
	if err := a.session.Reauthorize(ctx); err != nil {
		return err
	}
	return ErrSquareNotReady
}

func (a *squareAccess) refresh(ctx context.Context) error {
	token, err := a.service.client.RefreshToken(ctx, a.credential.RefreshToken)
	if errors.Is(err, square.ErrGrant) || errors.Is(err, square.ErrPermission) {
		return a.reject(ctx)
	}
	if err != nil {
		return ErrSquareUnavailable
	}
	if token.MerchantID != a.merchant {
		return a.reject(ctx)
	}
	if err := a.service.saveToken(ctx, a.session, a.tenant, token); err != nil {
		return err
	}
	a.credential = squareCredential{AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, ObtainedAt: a.service.now()}
	return nil
}

func (a *squareAccess) call(ctx context.Context, operation func(string) error) error {
	err := operation(a.credential.AccessToken)
	if errors.Is(err, square.ErrAccessToken) {
		if err = a.refresh(ctx); err != nil {
			return err
		}
		err = operation(a.credential.AccessToken)
		if errors.Is(err, square.ErrAccessToken) {
			return a.reject(ctx)
		}
	}
	if errors.Is(err, square.ErrPermission) || errors.Is(err, square.ErrGrant) {
		return a.reject(ctx)
	}
	if err != nil {
		return ErrSquareUnavailable
	}
	return nil
}
