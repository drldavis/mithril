package service

import (
	"context"
	"errors"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

type Provider string

const (
	ProviderMeta   Provider = "meta"
	ProviderSquare Provider = "square"
)

var (
	ErrInvalidProvider                    = errors.New("provider is invalid")
	ErrProviderCredentialStoreUnavailable = errors.New("provider credential store is unavailable")
	ErrProviderCredentialsNotFound        = errors.New("provider credentials not found")
)

type SaveProviderCredentials struct {
	TenantID          uuid.UUID
	Provider          Provider
	ExternalAccountID *string
	MetaTokenType     *string
	Credential        any
	ExpiresAt         *time.Time
}

type ProviderCredentialMetadata struct {
	Generation        uuid.UUID
	ExternalAccountID *string
	ExpiresAt         *time.Time
}

type ProviderCredentialStore interface {
	SaveConnected(context.Context, uuid.UUID, string, store.ProviderCredentialRecord) error
	FindConnected(context.Context, uuid.UUID, string) (store.ProviderCredentialRecord, error)
	Disconnect(context.Context, uuid.UUID, string) error
}

type ProviderCredentialService struct {
	store ProviderCredentialStore
	vault *credentials.Vault
}

func NewProviderCredentialService(providerStore ProviderCredentialStore, vault *credentials.Vault) *ProviderCredentialService {
	return &ProviderCredentialService{store: providerStore, vault: vault}
}

func (credentialService *ProviderCredentialService) WithStore(providerStore ProviderCredentialStore) *ProviderCredentialService {
	return NewProviderCredentialService(providerStore, credentialService.vault)
}

func (credentialService *ProviderCredentialService) Save(ctx context.Context, input SaveProviderCredentials) error {
	if !input.Provider.valid() {
		return ErrInvalidProvider
	}
	sealed, err := credentialService.vault.Seal(input.TenantID, string(input.Provider), input.Credential)
	if err != nil {
		return err
	}
	if err := credentialService.store.SaveConnected(ctx, input.TenantID, string(input.Provider), store.ProviderCredentialRecord{
		ExternalAccountID: input.ExternalAccountID,
		MetaTokenType:     input.MetaTokenType,
		Sealed:            sealed,
		ExpiresAt:         input.ExpiresAt,
	}); err != nil {
		return ErrProviderCredentialStoreUnavailable
	}
	return nil
}

func (credentialService *ProviderCredentialService) Load(
	ctx context.Context,
	tenantID uuid.UUID,
	provider Provider,
	destination any,
) (ProviderCredentialMetadata, error) {
	if !provider.valid() {
		return ProviderCredentialMetadata{}, ErrInvalidProvider
	}
	record, err := credentialService.store.FindConnected(ctx, tenantID, string(provider))
	if errors.Is(err, store.ErrProviderConnectionNotFound) {
		return ProviderCredentialMetadata{}, ErrProviderCredentialsNotFound
	}
	if err != nil {
		return ProviderCredentialMetadata{}, ErrProviderCredentialStoreUnavailable
	}
	if err := credentialService.vault.Open(tenantID, string(provider), record.Sealed, destination); err != nil {
		return ProviderCredentialMetadata{}, err
	}
	return ProviderCredentialMetadata{
		ExternalAccountID: record.ExternalAccountID,
		ExpiresAt:         record.ExpiresAt,
		Generation:        record.Generation,
	}, nil
}

func (credentialService *ProviderCredentialService) Disconnect(ctx context.Context, tenantID uuid.UUID, provider Provider) error {
	if !provider.valid() {
		return ErrInvalidProvider
	}
	err := credentialService.store.Disconnect(ctx, tenantID, string(provider))
	if errors.Is(err, store.ErrProviderConnectionNotFound) {
		return ErrProviderCredentialsNotFound
	}
	if err != nil {
		return ErrProviderCredentialStoreUnavailable
	}
	return nil
}

func (provider Provider) valid() bool {
	return provider == ProviderSquare || provider == ProviderMeta
}
