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
	AdAccountID   string
	AdAccountName string
	Currency      string
	Timezone      string
	DatasetID     string
	DatasetName   string
}

type ConnectionMetadata struct {
	Provider  string
	Status    string
	ExpiresAt *time.Time
	Selection *MetaSelection
}

type MetaSetup struct {
	AdAccountID string
	DatasetID   string
	BaselineIDs []string
}

type MetaConnectionStore struct {
	pool    *pgxpool.Pool
	queries *Queries
}

func NewMetaConnectionStore(pool *pgxpool.Pool) *MetaConnectionStore {
	return &MetaConnectionStore{pool: pool, queries: New(pool)}
}

func (s *MetaConnectionStore) ReplaceAttempt(ctx context.Context, tenant uuid.UUID, stateHash, bindingHash []byte, now, expiry time.Time) error {
	return s.queries.ReplaceMetaOAuthAttempt(ctx, ReplaceMetaOAuthAttemptParams{
		TenantID: tenant, StateHash: stateHash, BrowserBindingHash: bindingHash,
		CreatedAt: nullableTimestamp(&now), ExpiresAt: nullableTimestamp(&expiry),
	})
}

func (s *MetaConnectionStore) ClaimAttempt(ctx context.Context, stateHash, bindingHash []byte, now time.Time) (uuid.UUID, error) {
	tenant, err := s.queries.ClaimMetaOAuthAttempt(ctx, ClaimMetaOAuthAttemptParams{
		StateHash: stateHash, BrowserBindingHash: bindingHash, AtTime: nullableTimestamp(&now),
	})
	return tenant, staleIfMissing(err)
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

func (s *MetaConnectionStore) ListMetadata(ctx context.Context, tenant uuid.UUID) ([]ConnectionMetadata, error) {
	rows, err := s.queries.ListConnectionMetadata(ctx, tenant)
	if err != nil {
		return nil, err
	}
	result := make([]ConnectionMetadata, 0, len(rows))
	for _, row := range rows {
		item := ConnectionMetadata{Provider: row.Provider, Status: row.Status, ExpiresAt: timestampPointer(row.CredentialsExpiresAt)}
		if row.MetaAdAccountID.Valid && row.MetaDatasetID.Valid {
			item.Selection = &MetaSelection{AdAccountID: row.MetaAdAccountID.String, AdAccountName: row.MetaAdAccountName.String,
				Currency: row.MetaAdAccountCurrency.String, Timezone: row.MetaAdAccountTimezone.String,
				DatasetID: row.MetaDatasetID.String, DatasetName: row.MetaDatasetName.String}
		}
		result = append(result, item)
	}
	return result, nil
}

func (s *MetaConnectionStore) GetSetup(ctx context.Context, tenant, generation uuid.UUID, now func() time.Time) (MetaSetup, error) {
	checkedAt := now()
	row, err := s.queries.GetMetaSetup(ctx, GetMetaSetupParams{TenantID: tenant, CredentialGeneration: generation, AtTime: nullableTimestamp(&checkedAt)})
	if err != nil {
		return MetaSetup{}, staleIfMissing(err)
	}
	return MetaSetup{AdAccountID: row.MetaAdAccountID.String, DatasetID: row.MetaDatasetID.String, BaselineIDs: row.MetaSetupBaselineIds}, nil
}

func (s *MetaConnectionStore) BeginSetup(ctx context.Context, tenant, generation uuid.UUID, selection MetaSelection, baseline []string, now func() time.Time) (bool, error) {
	checkedAt := now()
	count, err := s.queries.BeginMetaDatasetSetup(ctx, BeginMetaDatasetSetupParams{
		TenantID: tenant, CredentialGeneration: generation, AtTime: nullableTimestamp(&checkedAt),
		MetaAdAccountID: nullableText(&selection.AdAccountID), MetaAdAccountName: nullableText(&selection.AdAccountName),
		MetaAdAccountCurrency: nullableText(&selection.Currency), MetaAdAccountTimezone: nullableText(&selection.Timezone),
		MetaSetupBaselineIds: baseline,
	})
	return count == 1, err
}

func (s *MetaConnectionStore) SaveSelection(ctx context.Context, tenant, generation uuid.UUID, selection MetaSelection, finishDatasetSetup bool, now func() time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	queries := s.queries.WithTx(tx)
	startedAt := now()
	var count int64
	if finishDatasetSetup {
		count, err = queries.CompleteMetaDatasetSetup(ctx, CompleteMetaDatasetSetupParams{
			TenantID: tenant, CredentialGeneration: generation, AtTime: nullableTimestamp(&startedAt),
			MetaAdAccountID: nullableText(&selection.AdAccountID), MetaAdAccountName: nullableText(&selection.AdAccountName),
			MetaAdAccountCurrency: nullableText(&selection.Currency), MetaAdAccountTimezone: nullableText(&selection.Timezone),
			MetaDatasetID: nullableText(&selection.DatasetID),
		})
	} else {
		count, err = queries.ChangeMetaAdAccount(ctx, ChangeMetaAdAccountParams{
			TenantID: tenant, CredentialGeneration: generation, AtTime: nullableTimestamp(&startedAt),
			MetaAdAccountID: nullableText(&selection.AdAccountID), MetaAdAccountName: nullableText(&selection.AdAccountName),
			MetaAdAccountCurrency: nullableText(&selection.Currency), MetaAdAccountTimezone: nullableText(&selection.Timezone),
		})
	}
	if err := changedRow(count, err); err != nil {
		return err
	}
	// UPDATE holds the row lock; a fresh check rolls back writes delayed past expiry.
	checkedAt := now()
	if _, err = queries.CheckMetaGeneration(ctx, CheckMetaGenerationParams{
		TenantID: tenant, CredentialGeneration: generation, AtTime: nullableTimestamp(&checkedAt),
	}); err != nil {
		return staleIfMissing(err)
	}
	return tx.Commit(ctx)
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
