package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrMetaOperationStale = errors.New("Meta operation is no longer current")

type MetaSelection struct {
	BusinessID    string
	AdAccountID   string
	AdAccountName string
	Currency      string
	Timezone      string
	DatasetID     string
	DatasetName   string
}

type ConnectionMetadata struct {
	Provider      string
	Status        string
	ExpiresAt     *time.Time
	MetaTokenType string
	Selection     *MetaSelection
}

type MetaDeliveryTarget struct {
	Generation  uuid.UUID
	BusinessID  string
	AdAccountID string
	DatasetID   string
}

type MetaSetup struct {
	BusinessID  string
	AdAccountID string
	DatasetID   string
}

type MetaConnectionStore struct {
	pool    *pgxpool.Pool
	queries *Queries
}

type MetaDatasetSetup struct {
	queries *Queries
}

func NewMetaConnectionStore(pool *pgxpool.Pool) *MetaConnectionStore {
	return &MetaConnectionStore{pool: pool, queries: New(pool)}
}

func (s *MetaConnectionStore) ReplaceAttempt(ctx context.Context, tenant uuid.UUID, stateHash, bindingHash []byte, now, expiry time.Time, purpose string) error {
	return s.queries.ReplaceMetaOAuthAttempt(ctx, ReplaceMetaOAuthAttemptParams{
		TenantID: tenant, StateHash: stateHash, BrowserBindingHash: bindingHash,
		CreatedAt: nullableTimestamp(&now), ExpiresAt: nullableTimestamp(&expiry),
		Purpose: purpose,
	})
}

func (s *MetaConnectionStore) ClaimAttempt(ctx context.Context, stateHash, bindingHash []byte, now time.Time) (uuid.UUID, string, error) {
	row, err := s.queries.ClaimMetaOAuthAttempt(ctx, ClaimMetaOAuthAttemptParams{
		StateHash: stateHash, BrowserBindingHash: bindingHash, AtTime: nullableTimestamp(&now),
	})
	return row.TenantID, row.Purpose, staleIfMissing(err)
}

func (s *MetaConnectionStore) CompleteAuthorization(ctx context.Context, tenant uuid.UUID, stateHash []byte, now func() time.Time, save func(*ProviderConnectionStore) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	queries := s.queries.WithTx(tx)
	checkAttempt := func() error {
		checkedAt := now()
		_, err := queries.LockMetaOAuthAttempt(ctx, LockMetaOAuthAttemptParams{
			TenantID: tenant, StateHash: stateHash, AtTime: nullableTimestamp(&checkedAt),
		})
		return staleIfMissing(err)
	}
	if err = checkAttempt(); err != nil {
		return err
	}
	if err = save(&ProviderConnectionStore{queries: queries}); err != nil {
		return err
	}
	// The lock or credential write may have waited beyond the attempt deadline.
	if err = checkAttempt(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *MetaConnectionStore) PromoteDelivery(ctx context.Context, tenant uuid.UUID, required MetaDeliveryTarget, now func() time.Time, save func(*ProviderConnectionStore) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	queries := s.queries.WithTx(tx)
	row, err := queries.LockMetaDeliveryTarget(ctx, tenant)
	if err != nil {
		return staleIfMissing(err)
	}
	if row.CredentialGeneration != required.Generation || row.ExternalAccountID.String != required.BusinessID ||
		row.MetaAdAccountID.String != required.AdAccountID || row.MetaDatasetID.String != required.DatasetID {
		return ErrMetaOperationStale
	}
	checkedAt := now()
	if _, err := queries.CheckMetaGeneration(ctx, CheckMetaGenerationParams{
		TenantID: tenant, CredentialGeneration: required.Generation, AtTime: nullableTimestamp(&checkedAt),
	}); err != nil {
		return staleIfMissing(err)
	}
	if err = save(&ProviderConnectionStore{queries: queries}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *MetaConnectionStore) GetDeliveryTarget(ctx context.Context, tenant uuid.UUID) (MetaDeliveryTarget, error) {
	row, err := s.queries.GetMetaDeliveryTarget(ctx, tenant)
	if err != nil {
		return MetaDeliveryTarget{}, staleIfMissing(err)
	}
	return MetaDeliveryTarget{Generation: row.CredentialGeneration, BusinessID: row.ExternalAccountID.String,
		AdAccountID: row.MetaAdAccountID.String, DatasetID: row.MetaDatasetID.String}, nil
}

func (s *MetaConnectionStore) ListMetadata(ctx context.Context, tenant uuid.UUID) ([]ConnectionMetadata, error) {
	rows, err := s.queries.ListConnectionMetadata(ctx, tenant)
	if err != nil {
		return nil, err
	}
	result := make([]ConnectionMetadata, 0, len(rows))
	for _, row := range rows {
		item := ConnectionMetadata{Provider: row.Provider, Status: row.Status, ExpiresAt: timestampPointer(row.CredentialsExpiresAt), MetaTokenType: row.MetaTokenType.String}
		if row.MetaAdAccountID.Valid && row.MetaDatasetID.Valid {
			item.Selection = &MetaSelection{AdAccountID: row.MetaAdAccountID.String, AdAccountName: row.MetaAdAccountName.String,
				Currency: row.MetaAdAccountCurrency.String, Timezone: row.MetaAdAccountTimezone.String,
				DatasetID: row.MetaDatasetID.String, DatasetName: row.MetaDatasetName.String}
		}
		result = append(result, item)
	}
	return result, nil
}

// WithDatasetSetupLock serializes lookup, external creation, and selection by Meta business.
func (s *MetaConnectionStore) WithDatasetSetupLock(ctx context.Context, businessID string, run func(*MetaDatasetSetup) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, "flywheel-meta-dataset:"+businessID); err != nil {
		return err
	}
	if err := run(&MetaDatasetSetup{queries: s.queries.WithTx(tx)}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *MetaDatasetSetup) Get(ctx context.Context, tenant, generation uuid.UUID, now func() time.Time) (MetaSetup, error) {
	checkedAt := now()
	row, err := s.queries.GetMetaSetup(ctx, GetMetaSetupParams{TenantID: tenant, CredentialGeneration: generation, AtTime: nullableTimestamp(&checkedAt)})
	if err != nil {
		return MetaSetup{}, staleIfMissing(err)
	}
	return MetaSetup{BusinessID: row.ExternalAccountID.String, AdAccountID: row.MetaAdAccountID.String, DatasetID: row.MetaDatasetID.String}, nil
}

func (s *MetaDatasetSetup) Save(ctx context.Context, tenant, generation uuid.UUID, selection MetaSelection, finishDatasetSetup bool, now func() time.Time) error {
	startedAt := now()
	var count int64
	var err error
	if finishDatasetSetup {
		count, err = s.queries.CompleteMetaDatasetSetup(ctx, CompleteMetaDatasetSetupParams{
			TenantID: tenant, CredentialGeneration: generation, AtTime: nullableTimestamp(&startedAt),
			ExternalAccountID: nullableText(&selection.BusinessID),
			MetaAdAccountID:   nullableText(&selection.AdAccountID), MetaAdAccountName: nullableText(&selection.AdAccountName),
			MetaAdAccountCurrency: nullableText(&selection.Currency), MetaAdAccountTimezone: nullableText(&selection.Timezone),
			MetaDatasetID: nullableText(&selection.DatasetID),
		})
	} else {
		count, err = s.queries.ChangeMetaAdAccount(ctx, ChangeMetaAdAccountParams{
			TenantID: tenant, CredentialGeneration: generation, AtTime: nullableTimestamp(&startedAt),
			BusinessID:      nullableText(&selection.BusinessID),
			MetaAdAccountID: nullableText(&selection.AdAccountID), MetaAdAccountName: nullableText(&selection.AdAccountName),
			MetaAdAccountCurrency: nullableText(&selection.Currency), MetaAdAccountTimezone: nullableText(&selection.Timezone),
		})
	}
	if err := changedRow(count, err); err != nil {
		return err
	}
	// UPDATE holds the row lock; a fresh check rolls back writes delayed past expiry.
	checkedAt := now()
	if _, err = s.queries.CheckMetaGeneration(ctx, CheckMetaGenerationParams{
		TenantID: tenant, CredentialGeneration: generation, AtTime: nullableTimestamp(&checkedAt),
	}); err != nil {
		return staleIfMissing(err)
	}
	return nil
}

func (s *MetaConnectionStore) Invalidate(ctx context.Context, tenant, generation uuid.UUID) error {
	count, err := s.queries.InvalidateMetaConnection(ctx, InvalidateMetaConnectionParams{TenantID: tenant, CredentialGeneration: generation})
	return changedRow(count, err)
}

func (s *MetaConnectionStore) UpdateExpiry(ctx context.Context, tenant, generation uuid.UUID, expiry *time.Time) error {
	count, err := s.queries.UpdateMetaExpiry(ctx, UpdateMetaExpiryParams{TenantID: tenant, CredentialGeneration: generation, ExpiresAt: nullableTimestamp(expiry)})
	return changedRow(count, err)
}

func (s *MetaConnectionStore) CheckGeneration(ctx context.Context, tenant, generation uuid.UUID, now func() time.Time) error {
	startedAt := now()
	row, err := s.queries.CheckMetaGeneration(ctx, CheckMetaGenerationParams{
		TenantID: tenant, CredentialGeneration: generation, AtTime: nullableTimestamp(&startedAt),
	})
	if err != nil {
		return staleIfMissing(err)
	}
	// Pool or database waits must not turn an expired credential into a successful read.
	if row.CredentialsExpiresAt.Valid && !now().Before(row.CredentialsExpiresAt.Time) {
		return ErrMetaOperationStale
	}
	return nil
}

func staleIfMissing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrMetaOperationStale
	}
	return err
}

func changedRow(count int64, err error) error {
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrMetaOperationStale
	}
	return nil
}

func (s *MetaConnectionStore) ReportingState(ctx context.Context, tenant uuid.UUID) (ReportingState, error) {
	return NewReportingStore(s.pool).State(ctx, tenant)
}
