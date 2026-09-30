package store

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrSquareNotFound = errors.New("square record not found")
	ErrSquareStore    = errors.New("square storage unavailable")
	ErrSquareBusy     = errors.New("square connection busy")
)

type SquareConnection struct {
	ID                uuid.UUID
	MerchantID        *string
	Status            string
	CreatedAt         time.Time
	Checkpoint        *time.Time
	LastSyncedAt      *time.Time
	TrackingStartedAt *time.Time
	SyncFailed        bool
	LocationIDs       []string
	MerchantName      *string
}

type SquareStore struct {
	pool    *pgxpool.Pool
	queries *Queries
}

func NewSquareStore(pool *pgxpool.Pool) *SquareStore {
	return &SquareStore{pool: pool, queries: New(pool)}
}

func squareError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSquareNotFound
	}
	if err != nil {
		return ErrSquareStore
	}
	return nil
}

func loadSquareConnection(ctx context.Context, queries *Queries, tenant uuid.UUID) (SquareConnection, error) {
	row, err := queries.ReadSquareConnection(ctx, tenant)
	if err != nil {
		return SquareConnection{}, squareError(err)
	}
	return SquareConnection{ID: row.ID, MerchantID: textPointer(row.ExternalAccountID), Status: row.Status,
		CreatedAt: row.CreatedAt.Time, Checkpoint: timestampPointer(row.SquarePaymentCheckpointAt),
		LastSyncedAt: timestampPointer(row.SquareLastSyncedAt), TrackingStartedAt: timestampPointer(row.SquareTrackingStartedAt),
		SyncFailed: row.SquareSyncFailed, LocationIDs: row.SquareKnownLocationIds, MerchantName: textPointer(row.SquareMerchantName)}, nil
}

func (s *SquareStore) Connection(ctx context.Context, tenant uuid.UUID) (SquareConnection, error) {
	return loadSquareConnection(ctx, s.queries, tenant)
}

func (s *SquareStore) ProviderStatus(ctx context.Context, tenant uuid.UUID, provider string) (string, error) {
	status, err := s.queries.ReadProviderStatus(ctx, ReadProviderStatusParams{TenantID: tenant, Provider: provider})
	if errors.Is(err, pgx.ErrNoRows) {
		return "disconnected", nil
	}
	return status, squareError(err)
}

func (s *SquareStore) Tenants(ctx context.Context) ([]uuid.UUID, error) {
	v, e := s.queries.ListSquareTenants(ctx)
	return v, squareError(e)
}

func (s *SquareStore) CreateAttempt(ctx context.Context, hash []byte, tenant uuid.UUID, expires time.Time) error {
	return squareError(s.queries.CreateSquareAttempt(ctx, CreateSquareAttemptParams{StateHash: hash, TenantID: tenant, ExpiresAt: nullableTimestamp(&expires)}))
}

func (s *SquareStore) ConsumeAttempt(ctx context.Context, hash []byte, now time.Time) (uuid.UUID, error) {
	v, e := s.queries.ConsumeSquareAttempt(ctx, ConsumeSquareAttemptParams{StateHash: hash, ExpiresAt: nullableTimestamp(&now)})
	return v, squareError(e)
}

func (s *SquareStore) DeleteExpiredAttempts(ctx context.Context, now time.Time) error {
	return squareError(s.queries.DeleteExpiredSquareAttempts(ctx, nullableTimestamp(&now)))
}

func (s *SquareSession) Connection(ctx context.Context) (SquareConnection, error) {
	return loadSquareConnection(ctx, s.queries, s.tenant)
}

func (s *SquareSession) Reauthorize(ctx context.Context) error {
	return squareError(s.queries.ReauthorizeSquareConnection(ctx, s.tenant))
}

func (s *SquareSession) Fail(ctx context.Context) error {
	return squareError(s.queries.RecordSquareFailure(ctx, s.tenant))
}

func (s *SquareSession) Locations(ctx context.Context, ids []string) error {
	unique := make(map[string]bool)
	for _, id := range ids {
		if id == "" {
			return ErrSquareStore
		}
		unique[id] = true
	}
	normalized := make([]string, 0, len(unique))
	for id := range unique {
		normalized = append(normalized, id)
	}
	sort.Strings(normalized)
	return squareError(s.queries.RecordSquareLocations(ctx, RecordSquareLocationsParams{TenantID: s.tenant, SquareKnownLocationIds: normalized}))
}

func (s *SquareSession) Finish(ctx context.Context, checkpoint, now time.Time) error {
	return squareError(s.queries.FinishSquareSync(ctx, FinishSquareSyncParams{TenantID: s.tenant, SquarePaymentCheckpointAt: nullableTimestamp(&checkpoint), SquareLastSyncedAt: nullableTimestamp(&now)}))
}

func (s *SquareSession) MerchantName(ctx context.Context, name string) error {
	return squareError(s.queries.UpdateSquareMerchantName(ctx, UpdateSquareMerchantNameParams{TenantID: s.tenant, SquareMerchantName: nullableText(&name)}))
}

func (s *SquareSession) Activate(ctx context.Context, now time.Time) (time.Time, error) {
	v, e := s.queries.ActivateSquareTracking(ctx, ActivateSquareTrackingParams{TenantID: s.tenant, SquareTrackingStartedAt: nullableTimestamp(&now)})
	return v.Time, squareError(e)
}
