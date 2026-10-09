package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log/slog"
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
	ReportingPageIDs   []string         `json:"reporting_page_ids,omitempty"`
	PageGrants         []meta.PageGrant `json:"page_grants,omitempty"`
	AccessToken        string           `json:"access_token"`
	SubjectID          string           `json:"subject_id,omitempty"`
	TokenType          string           `json:"token_type,omitempty"`
	LegacySystemUserID string           `json:"system_user_id,omitempty"`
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

func (s *MetaConnectionService) Authorize(ctx context.Context, tenant uuid.UUID, purpose string) (MetaAuthorization, error) {
	if s.client == nil {
		return MetaAuthorization{}, ErrProviderUnavailable
	}
	if purpose == "" {
		purpose = "setup"
	}
	if purpose != "setup" {
		return MetaAuthorization{}, ErrConnectionNotReady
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
	if err := s.connections.ReplaceAttempt(ctx, tenant, secretHash(state), secretHash(binding), now, expiry, purpose); err != nil {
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
	tenant, purpose, err := s.connections.ClaimAttempt(ctx, secretHash(state), secretHash(binding), s.now())
	if err != nil {
		return false, connectionStoreError(err)
	}
	if purpose != "setup" {
		return true, ErrConnectionNotReady
	}
	if denied || code == "" {
		return true, ErrConnectionNotReady
	}
	token, err := s.client.ExchangeCode(ctx, code, s.now())
	if err != nil {
		slog.WarnContext(ctx, "Meta authorization failed", "stage", "exchange_code")
		return true, ErrProviderUnavailable
	}
	inspection, err := s.client.InspectToken(ctx, token.AccessToken)
	if err != nil {
		slog.WarnContext(ctx, "Meta authorization failed", "stage", "inspect_token")
		return true, ErrProviderUnavailable
	}
	if inspection.Type != "USER" {
		return true, ErrConnectionNotReady
	}
	originalSubject := inspection.Subject
	token, err = s.client.ExtendUserToken(ctx, token.AccessToken, s.now())
	if err != nil {
		slog.WarnContext(ctx, "Meta authorization failed", "stage", "extend_user_token")
		return true, ErrProviderUnavailable
	}
	inspection, err = s.client.InspectToken(ctx, token.AccessToken)
	if err != nil || inspection.Type != "USER" || inspection.Subject != originalSubject {
		slog.WarnContext(ctx, "Meta authorization failed", "stage", "inspect_extended_token")
		return true, ErrProviderUnavailable
	}
	expiry := meta.EarlierExpiry(token.ExpiresAt, inspection.ExpiresAt)
	if expired(expiry, s.now()) {
		return true, ErrConnectionNotReady
	}
	err = s.client.ValidateUserIdentity(ctx, token.AccessToken, inspection.Subject)
	if err != nil {
		slog.WarnContext(ctx, "Meta authorization failed", "stage", "identify_business")
		return true, ErrProviderUnavailable
	}
	if expired(expiry, s.now()) {
		return true, ErrConnectionNotReady
	}
	pageGrants, pageErr := s.client.PageGrants(ctx, token.AccessToken, inspection.Subject)
	if pageErr != nil {
		// Reporting grants are optional for the existing dataset connection.
		pageGrants = nil
		slog.WarnContext(ctx, "Meta reporting Page access unavailable")
	}
	var business string
	previous, previousErr := s.connections.GetDeliveryTarget(ctx, tenant)
	if previousErr == nil {
		available, assetErr := s.client.UserAssets(ctx, token.AccessToken)
		if assetErr != nil {
			return true, ErrProviderUnavailable
		}
		for _, account := range available.AdAccounts {
			if account.ID == previous.AdAccountID && account.BusinessID == previous.BusinessID {
				business = previous.BusinessID
			}
		}
	} else if !errors.Is(previousErr, store.ErrMetaOperationStale) {
		return true, ErrServiceUnavailable
	}
	var businessID *string
	if business != "" {
		businessID = &business
	}
	err = s.connections.CompleteAuthorization(ctx, tenant, secretHash(state), s.now, func(txStore *store.ProviderConnectionStore) error {
		if err := s.credentials.WithStore(txStore).Save(ctx, SaveProviderCredentials{
			TenantID: tenant, Provider: ProviderMeta, ExternalAccountID: businessID,
			MetaTokenType: &inspection.Type,
			Credential:    metaCredential{AccessToken: token.AccessToken, SubjectID: inspection.Subject, TokenType: inspection.Type, PageGrants: pageGrants}, ExpiresAt: expiry,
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
	assets, err := s.assets(ctx, credential, metadata)
	if err != nil {
		return meta.Assets{}, s.providerError(ctx, tenant, metadata.Generation, err, true)
	}
	if err = s.connections.CheckGeneration(ctx, tenant, metadata.Generation, s.now); err != nil {
		return meta.Assets{}, connectionStoreError(err)
	}
	return assets, nil
}

func (s *MetaConnectionService) Select(ctx context.Context, tenant uuid.UUID, accountID string) (MetaSelection, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	credential, metadata, err := s.loadUsableCredentials(ctx, tenant)
	if err != nil {
		return MetaSelection{}, err
	}
	assets, err := s.assets(ctx, credential, metadata)
	if err != nil {
		return MetaSelection{}, s.providerError(ctx, tenant, metadata.Generation, err, true)
	}
	selection := MetaSelection{Status: "connected"}
	if credential.TokenType == "USER" {
		selection.Status = "delivery_authorization_required"
	}
	for _, account := range assets.AdAccounts {
		if account.ID == accountID {
			selection.AdAccount = account
		}
	}
	if selection.AdAccount.ID == "" {
		return MetaSelection{}, ErrAssetUnavailable
	}
	businessID := selection.AdAccount.BusinessID
	if credential.TokenType == "SYSTEM_USER" {
		businessID = *metadata.ExternalAccountID
	}
	if metadata.ExternalAccountID != nil && *metadata.ExternalAccountID != businessID {
		return MetaSelection{}, ErrAssetUnavailable
	}
	err = s.connections.WithDatasetSetupLock(ctx, businessID, func(setupStore *store.MetaDatasetSetup) error {
		setup, setupErr := setupStore.Get(ctx, tenant, metadata.Generation, s.now)
		if setupErr != nil {
			return connectionStoreError(setupErr)
		}
		if setup.BusinessID != "" && setup.BusinessID != businessID {
			return ErrAssetUnavailable
		}
		previouslyConnected := setup.DatasetID != ""
		if previouslyConnected && setup.AdAccountID == accountID {
			selection.Dataset = meta.Dataset{ID: setup.DatasetID, Name: meta.FlywheelDatasetName}
			if setupErr = s.ensureDatasetAssociation(ctx, credential.AccessToken, businessID, accountID, setup.DatasetID); setupErr != nil {
				return s.providerError(ctx, tenant, metadata.Generation, setupErr, false)
			}
			if setupErr = s.connections.CheckGeneration(ctx, tenant, metadata.Generation, s.now); setupErr != nil {
				return connectionStoreError(setupErr)
			}
			return nil
		}
		selection.Dataset, setupErr = s.resolveDataset(ctx, tenant, metadata, credential.AccessToken, businessID, setup)
		if setupErr != nil {
			return setupErr
		}
		if setupErr = s.ensureDatasetAssociation(ctx, credential.AccessToken, businessID, accountID, selection.Dataset.ID); setupErr != nil {
			return s.providerError(ctx, tenant, metadata.Generation, setupErr, false)
		}
		return connectionStoreError(setupStore.Save(ctx, tenant, metadata.Generation, store.MetaSelection{
			AdAccountID: selection.AdAccount.ID, AdAccountName: selection.AdAccount.Name,
			Currency: selection.AdAccount.Currency, Timezone: selection.AdAccount.Timezone,
			DatasetID: selection.Dataset.ID, DatasetName: selection.Dataset.Name, BusinessID: businessID,
		}, !previouslyConnected, s.now))
	})
	if err != nil {
		if errors.Is(err, ErrProviderUnavailable) || errors.Is(err, ErrAssetUnavailable) ||
			errors.Is(err, ErrConnectionNotReady) || errors.Is(err, ErrServiceUnavailable) {
			return MetaSelection{}, err
		}
		return MetaSelection{}, connectionStoreError(err)
	}
	if credential.TokenType == "USER" && s.client.UsesOnBehalfOf() {
		if err := s.provisionSystemAccess(ctx, tenant, credential, metadata, businessID, selection.AdAccount.ID, selection.Dataset.ID); err != nil {
			return MetaSelection{}, err
		}
		selection.Status = "connected"
	}
	return selection, nil
}

func (s *MetaConnectionService) provisionSystemAccess(ctx context.Context, tenant uuid.UUID, credential metaCredential, metadata ProviderCredentialMetadata, businessID, accountID, datasetID string) error {
	token, inspection, err := s.client.ProvisionSystemUser(ctx, credential.AccessToken, businessID, accountID, datasetID)
	if err != nil {
		slog.WarnContext(ctx, "Meta system-user provisioning failed", "stage", "on_behalf_of")
		return ErrProviderUnavailable
	}
	assets, err := s.client.Assets(ctx, token.AccessToken, businessID)
	if err != nil {
		slog.WarnContext(ctx, "Meta system-user provisioning failed", "stage", "verify_ad_account")
		return ErrProviderUnavailable
	}
	found := false
	for _, account := range assets.AdAccounts {
		found = found || account.ID == accountID
	}
	if !found {
		return ErrAssetUnavailable
	}
	linked, err := s.client.DatasetLinked(ctx, token.AccessToken, accountID, datasetID)
	if err != nil || !linked {
		slog.WarnContext(ctx, "Meta system-user provisioning failed", "stage", "verify_dataset_association")
		return ErrProviderUnavailable
	}
	if expired(inspection.ExpiresAt, s.now()) {
		return ErrConnectionNotReady
	}
	if len(credential.PageGrants) == 0 {
		credential.PageGrants, err = s.client.PageGrants(ctx, credential.AccessToken, credential.SubjectID)
		if err != nil {
			return ErrProviderUnavailable
		}
	}
	reportingPages, reportingErr := s.client.ProvisionReportingPages(ctx, credential.AccessToken, businessID, token.AccessToken, inspection, credential.PageGrants)
	if reportingErr != nil {
		slog.WarnContext(ctx, "Meta reporting provisioning unavailable", "reason", reportingErr.Error())
		// Retain the bootstrap grant so setup can retry without another login.
		// A partial system credential must never be presented as connected.
		return ErrProviderUnavailable
	}
	target := store.MetaDeliveryTarget{Generation: metadata.Generation, BusinessID: businessID, AdAccountID: accountID, DatasetID: datasetID}
	err = s.connections.PromoteDelivery(ctx, tenant, target, s.now, func(txStore *store.ProviderConnectionStore) error {
		if err := s.credentials.WithStore(txStore).Save(ctx, SaveProviderCredentials{
			TenantID: tenant, Provider: ProviderMeta, ExternalAccountID: &businessID,
			MetaTokenType: &inspection.Type,
			Credential:    metaCredential{AccessToken: token.AccessToken, SubjectID: inspection.Subject, TokenType: inspection.Type, ReportingPageIDs: reportingPages},
			ExpiresAt:     inspection.ExpiresAt,
		}); err != nil {
			return err
		}
		if expired(inspection.ExpiresAt, s.now()) {
			return store.ErrMetaOperationStale
		}
		return nil
	})
	return connectionStoreError(err)
}

func (s *MetaConnectionService) assets(ctx context.Context, credential metaCredential, metadata ProviderCredentialMetadata) (meta.Assets, error) {
	if credential.TokenType == "USER" {
		return s.client.UserAssets(ctx, credential.AccessToken)
	}
	return s.client.Assets(ctx, credential.AccessToken, *metadata.ExternalAccountID)
}

func (s *MetaConnectionService) resolveDataset(ctx context.Context, tenant uuid.UUID, metadata ProviderCredentialMetadata, token, business string, setup store.MetaSetup) (meta.Dataset, error) {
	if setup.DatasetID != "" {
		return meta.Dataset{ID: setup.DatasetID, Name: meta.FlywheelDatasetName}, nil
	}
	rows, err := s.client.BusinessDatasets(ctx, token, business)
	if err != nil {
		return meta.Dataset{}, s.providerError(ctx, tenant, metadata.Generation, err, false)
	}
	var matched meta.Dataset
	for _, row := range rows {
		if row.Name == meta.FlywheelDatasetName {
			if matched.ID != "" {
				slog.WarnContext(ctx, "Meta dataset setup failed", "stage", "find_dataset", "reason", "multiple_name_matches")
				return meta.Dataset{}, ErrProviderUnavailable
			}
			matched = row
		}
	}
	if matched.ID != "" {
		return matched, nil
	}
	created, err := s.client.CreateDataset(ctx, token, business)
	if err != nil {
		slog.WarnContext(ctx, "Meta dataset setup failed", "stage", "create_dataset")
		return meta.Dataset{}, s.providerError(ctx, tenant, metadata.Generation, err, false)
	}
	return created, nil
}

func (s *MetaConnectionService) ensureDatasetAssociation(ctx context.Context, token, businessID, accountID, datasetID string) error {
	linked, err := s.client.DatasetLinked(ctx, token, accountID, datasetID)
	if err != nil || linked {
		return err
	}
	if err = s.client.AssociateDataset(ctx, token, businessID, datasetID, accountID); err != nil {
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
	if credential.SubjectID == "" && credential.LegacySystemUserID != "" {
		credential.SubjectID = credential.LegacySystemUserID
		credential.TokenType = "SYSTEM_USER"
	}
	if credential.AccessToken == "" || !meta.ValidDatasetID(credential.SubjectID) ||
		(credential.TokenType != "USER" && credential.TokenType != "SYSTEM_USER") ||
		(credential.TokenType == "SYSTEM_USER" && metadata.ExternalAccountID == nil) ||
		(metadata.ExternalAccountID != nil && !meta.ValidDatasetID(*metadata.ExternalAccountID)) {
		return credential, metadata, errors.New("invalid stored Meta credential")
	}
	inspection, err := s.client.InspectToken(ctx, credential.AccessToken)
	if err != nil {
		return credential, metadata, s.providerError(ctx, tenant, metadata.Generation, err, true)
	}
	if inspection.Subject != credential.SubjectID || inspection.Type != credential.TokenType {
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
