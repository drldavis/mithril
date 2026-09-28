package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/drldavis/mithril/internal/meta"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

const MetaAttemptLifetime = 10 * time.Minute

type MetaConnectionService struct {
	connections *store.MetaConnectionStore
	credentials *ProviderCredentialService
	client      *meta.Client
	now         func() time.Time
}

type MetaAuthorization struct {
	URL       string
	State     string
	Binding   string
	ExpiresAt time.Time
}

type metaCredential struct {
	AccessToken  string `json:"access_token"`
	SystemUserID string `json:"system_user_id"`
}

type MetaSelection struct {
	Status    string         `json:"status"`
	AdAccount meta.AdAccount `json:"ad_account"`
	Dataset   meta.Dataset   `json:"dataset"`
}

func NewMetaConnectionService(connections *store.MetaConnectionStore, credentials *ProviderCredentialService, client *meta.Client, now func() time.Time) *MetaConnectionService {
	if now == nil {
		now = time.Now
	}
	return &MetaConnectionService{connections: connections, credentials: credentials, client: client, now: now}
}

func (s *MetaConnectionService) Authorize(ctx context.Context, tenant uuid.UUID) (MetaAuthorization, error) {
	if s.client == nil {
		return MetaAuthorization{}, ErrProviderUnavailable
	}
	state, err := randomSecret()
	if err != nil {
		return MetaAuthorization{}, err
	}
	binding, err := randomSecret()
	if err != nil {
		return MetaAuthorization{}, err
	}
	now := s.now()
	expiry := now.Add(MetaAttemptLifetime)
	if err := s.connections.ReplaceAttempt(ctx, tenant, secretHash(state), secretHash(binding), now, expiry); err != nil {
		return MetaAuthorization{}, ErrServiceUnavailable
	}
	return MetaAuthorization{URL: s.client.AuthorizationURL(state), State: state, Binding: binding, ExpiresAt: expiry}, nil
}

// Complete returns whether the bound attempt was claimed, including unsuccessful exchanges.
func (s *MetaConnectionService) Complete(ctx context.Context, state, binding, code string, denied bool) (bool, error) {
	if s.client == nil {
		return false, ErrProviderUnavailable
	}
	if !validSecret(state) || !validSecret(binding) {
		return false, ErrConnectionNotReady
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tenant, err := s.connections.ClaimAttempt(ctx, secretHash(state), secretHash(binding), s.now())
	if err != nil {
		return false, connectionStoreError(err)
	}
	if denied || code == "" {
		return true, ErrConnectionNotReady
	}
	token, err := s.client.ExchangeCode(ctx, code, s.now())
	if err != nil {
		return true, ErrProviderUnavailable
	}
	inspection, err := s.client.InspectToken(ctx, token.AccessToken)
	if err != nil {
		return true, ErrProviderUnavailable
	}
	expiry := meta.EarlierExpiry(token.ExpiresAt, inspection.ExpiresAt)
	if expired(expiry, s.now()) {
		return true, ErrConnectionNotReady
	}
	business, err := s.client.BusinessIdentity(ctx, token.AccessToken, inspection.Subject)
	if err != nil {
		return true, ErrProviderUnavailable
	}
	if expired(expiry, s.now()) {
		return true, ErrConnectionNotReady
	}
	err = s.connections.CompleteAuthorization(ctx, tenant, secretHash(state), s.now, func(txStore *store.ProviderConnectionStore) error {
		if err := s.credentials.WithStore(txStore).Save(ctx, SaveProviderCredentials{
			TenantID: tenant, Provider: ProviderMeta, ExternalAccountID: &business,
			Credential: metaCredential{AccessToken: token.AccessToken, SystemUserID: inspection.Subject}, ExpiresAt: expiry,
		}); err != nil {
			return err
		}
		if expired(expiry, s.now()) {
			return store.ErrMetaOperationStale
		}
		return nil
	})
	return true, connectionStoreError(err)
}

func (s *MetaConnectionService) Assets(ctx context.Context, tenant uuid.UUID) (meta.Assets, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	credential, metadata, err := s.loadUsableCredentials(ctx, tenant)
	if err != nil {
		return meta.Assets{}, err
	}
	assets, err := s.client.Assets(ctx, credential.AccessToken, *metadata.ExternalAccountID)
	if err != nil {
		return meta.Assets{}, s.providerError(ctx, tenant, metadata.Generation, err, true)
	}
	if err = s.connections.CheckGeneration(ctx, tenant, metadata.Generation, s.now); err != nil {
		return meta.Assets{}, connectionStoreError(err)
	}
	return assets, nil
}

func (s *MetaConnectionService) Select(ctx context.Context, tenant uuid.UUID, accountID string) (MetaSelection, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	credential, metadata, err := s.loadUsableCredentials(ctx, tenant)
	if err != nil {
		return MetaSelection{}, err
	}
	assets, err := s.client.Assets(ctx, credential.AccessToken, *metadata.ExternalAccountID)
	if err != nil {
		return MetaSelection{}, s.providerError(ctx, tenant, metadata.Generation, err, true)
	}
	selection := MetaSelection{Status: "connected"}
	for _, account := range assets.AdAccounts {
		if account.ID == accountID {
			selection.AdAccount = account
		}
	}
	if selection.AdAccount.ID == "" {
		return MetaSelection{}, ErrAssetUnavailable
	}
	setup, err := s.connections.GetSetup(ctx, tenant, metadata.Generation, s.now)
	if err != nil {
		return MetaSelection{}, connectionStoreError(err)
	}
	previouslyConnected := setup.DatasetID != ""
	if previouslyConnected && setup.AdAccountID == accountID {
		selection.Dataset = meta.Dataset{ID: setup.DatasetID, Name: meta.FlywheelDatasetName}
		return selection, nil
	}
	selection.Dataset, err = s.resolveDataset(ctx, tenant, metadata, credential.AccessToken, selection.AdAccount, setup)
	if err != nil {
		return MetaSelection{}, err
	}
	if err = s.ensureDatasetAssociation(ctx, credential.AccessToken, accountID, selection.Dataset.ID); err != nil {
		return MetaSelection{}, s.providerError(ctx, tenant, metadata.Generation, err, false)
	}
	err = s.connections.SaveSelection(ctx, tenant, metadata.Generation, store.MetaSelection{
		AdAccountID: selection.AdAccount.ID, AdAccountName: selection.AdAccount.Name,
		Currency: selection.AdAccount.Currency, Timezone: selection.AdAccount.Timezone,
		DatasetID: selection.Dataset.ID, DatasetName: selection.Dataset.Name,
	}, !previouslyConnected, s.now)
	if err != nil {
		return MetaSelection{}, connectionStoreError(err)
	}
	return selection, nil
}

func (s *MetaConnectionService) resolveDataset(ctx context.Context, tenant uuid.UUID, metadata ProviderCredentialMetadata, token string, account meta.AdAccount, setup store.MetaSetup) (meta.Dataset, error) {
	if setup.DatasetID != "" {
		return meta.Dataset{ID: setup.DatasetID, Name: meta.FlywheelDatasetName}, nil
	}
	business := *metadata.ExternalAccountID
	if setup.BaselineIDs == nil {
		rows, err := s.client.BusinessDatasets(ctx, token, business)
		if err != nil {
			return meta.Dataset{}, s.providerError(ctx, tenant, metadata.Generation, err, false)
		}
		baseline := make([]string, 0, len(rows))
		for _, row := range rows {
			baseline = append(baseline, row.ID)
		}
		started, err := s.connections.BeginSetup(ctx, tenant, metadata.Generation, store.MetaSelection{
			AdAccountID: account.ID, AdAccountName: account.Name, Currency: account.Currency, Timezone: account.Timezone,
		}, baseline, s.now)
		if err != nil {
			return meta.Dataset{}, connectionStoreError(err)
		}
		setup, err = s.connections.GetSetup(ctx, tenant, metadata.Generation, s.now)
		if err != nil {
			return meta.Dataset{}, connectionStoreError(err)
		}
		// A started attempt may have reached Meta even if its response was lost. Never issue a second create for it.
		if started {
			if err = s.client.CreateDataset(ctx, token, business, account.ID); err != nil {
				return meta.Dataset{}, s.providerError(ctx, tenant, metadata.Generation, err, false)
			}
		}
	}
	rows, err := s.client.BusinessDatasets(ctx, token, business)
	if err != nil {
		return meta.Dataset{}, s.providerError(ctx, tenant, metadata.Generation, err, false)
	}
	known := make(map[string]bool, len(setup.BaselineIDs))
	for _, id := range setup.BaselineIDs {
		known[id] = true
	}
	var created meta.Dataset
	for _, row := range rows {
		if row.Name == meta.FlywheelDatasetName && !known[row.ID] {
			if created.ID != "" {
				return meta.Dataset{}, ErrProviderUnavailable
			}
			created = row
		}
	}
	if created.ID == "" {
		return meta.Dataset{}, ErrProviderUnavailable
	}
	return created, nil
}

func (s *MetaConnectionService) ensureDatasetAssociation(ctx context.Context, token, accountID, datasetID string) error {
	linked, err := s.client.DatasetLinked(ctx, token, accountID, datasetID)
	if err != nil || linked {
		return err
	}
	if err = s.client.AssociateDataset(ctx, token, datasetID, accountID); err != nil {
		return err
	}
	linked, err = s.client.DatasetLinked(ctx, token, accountID, datasetID)
	if err != nil {
		return err
	}
	if !linked {
		return meta.ErrUnavailable
	}
	return nil
}

func (s *MetaConnectionService) loadUsableCredentials(ctx context.Context, tenant uuid.UUID) (metaCredential, ProviderCredentialMetadata, error) {
	var credential metaCredential
	if s.client == nil {
		return credential, ProviderCredentialMetadata{}, ErrProviderUnavailable
	}
	metadata, err := s.credentials.Load(ctx, tenant, ProviderMeta, &credential)
	if errors.Is(err, ErrProviderCredentialsNotFound) {
		return credential, metadata, ErrConnectionNotReady
	}
	if errors.Is(err, ErrProviderCredentialStoreUnavailable) {
		return credential, metadata, ErrServiceUnavailable
	}
	if err != nil {
		return credential, metadata, err
	}
	if expired(metadata.ExpiresAt, s.now()) {
		return credential, metadata, s.invalidate(ctx, tenant, metadata.Generation)
	}
	if credential.AccessToken == "" || !meta.ValidDatasetID(credential.SystemUserID) ||
		metadata.ExternalAccountID == nil || !meta.ValidDatasetID(*metadata.ExternalAccountID) {
		return credential, metadata, errors.New("invalid stored Meta credential")
	}
	inspection, err := s.client.InspectToken(ctx, credential.AccessToken)
	if err != nil {
		return credential, metadata, s.providerError(ctx, tenant, metadata.Generation, err, true)
	}
	if inspection.Subject != credential.SystemUserID {
		return credential, metadata, s.invalidate(ctx, tenant, metadata.Generation)
	}
	expiry := meta.EarlierExpiry(metadata.ExpiresAt, inspection.ExpiresAt)
	if expired(expiry, s.now()) {
		return credential, metadata, s.invalidate(ctx, tenant, metadata.Generation)
	}
	if err = s.connections.UpdateExpiry(ctx, tenant, metadata.Generation, expiry); err != nil {
		return credential, metadata, connectionStoreError(err)
	}
	return credential, metadata, nil
}

func (s *MetaConnectionService) providerError(ctx context.Context, tenant, generation uuid.UUID, err error, inventory bool) error {
	if errors.Is(err, meta.ErrAuthorization) || (inventory && errors.Is(err, meta.ErrPermission)) {
		return s.invalidate(ctx, tenant, generation)
	}
	if errors.Is(err, meta.ErrPermission) {
		return ErrAssetUnavailable
	}
	return ErrProviderUnavailable
}

func (s *MetaConnectionService) invalidate(ctx context.Context, tenant, generation uuid.UUID) error {
	if err := s.connections.Invalidate(ctx, tenant, generation); err != nil {
		return connectionStoreError(err)
	}
	return ErrConnectionNotReady
}

func connectionStoreError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrMetaOperationStale) {
		return ErrConnectionNotReady
	}
	return ErrServiceUnavailable
}

func expired(expiry *time.Time, now time.Time) bool { return expiry != nil && !now.Before(*expiry) }

func randomSecret() (string, error) {
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes[:]), nil
}

func validSecret(value string) bool {
	bytes, err := base64.RawURLEncoding.DecodeString(value)
	return err == nil && len(bytes) == 32 && base64.RawURLEncoding.EncodeToString(bytes) == value
}

func secretHash(value string) []byte {
	hash := sha256.Sum256([]byte(value))
	return hash[:]
}
