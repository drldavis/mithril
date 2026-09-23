package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrIdentityNotFound = errors.New("identity not found")
	ErrTenantMismatch   = errors.New("user belongs to another tenant")
)

type Identity struct {
	UserID     uuid.UUID
	TenantID   uuid.UUID
	ClerkOrgID string
	TenantName string
}

type TenantIdentity struct {
	ID         uuid.UUID
	ClerkOrgID string
	Name       string
}

type IdentityStore struct {
	pool    *pgxpool.Pool
	queries *Queries
}

func NewIdentityStore(pool *pgxpool.Pool) *IdentityStore {
	return &IdentityStore{pool: pool, queries: New(pool)}
}

func (identityStore *IdentityStore) FindIdentityByClerkUserID(ctx context.Context, clerkUserID string) (Identity, error) {
	row, err := identityStore.queries.FindIdentityByClerkUserID(ctx, clerkUserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Identity{}, ErrIdentityNotFound
	}
	if err != nil {
		return Identity{}, fmt.Errorf("find identity: %w", err)
	}
	return Identity{
		UserID:     row.UserID,
		TenantID:   row.TenantID,
		ClerkOrgID: row.ClerkOrgID,
		TenantName: row.TenantName,
	}, nil
}

func (identityStore *IdentityStore) FindTenantByClerkOrgID(ctx context.Context, clerkOrgID string) (TenantIdentity, error) {
	row, err := identityStore.queries.FindTenantByClerkOrgID(ctx, clerkOrgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return TenantIdentity{}, ErrIdentityNotFound
	}
	if err != nil {
		return TenantIdentity{}, fmt.Errorf("find tenant: %w", err)
	}
	return TenantIdentity{ID: row.ID, ClerkOrgID: row.ClerkOrgID, Name: row.Name}, nil
}

func (identityStore *IdentityStore) ResolveOrProvision(ctx context.Context, clerkUserID, clerkOrgID, tenantName string) (Identity, error) {
	tx, err := identityStore.pool.Begin(ctx)
	if err != nil {
		return Identity{}, fmt.Errorf("begin identity transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := identityStore.queries.WithTx(tx)
	tenant, err := queries.ResolveTenant(ctx, ResolveTenantParams{
		ClerkOrgID: clerkOrgID,
		Name:       tenantName,
	})
	if err != nil {
		return Identity{}, fmt.Errorf("resolve tenant: %w", err)
	}
	user, err := queries.ResolveUser(ctx, ResolveUserParams{
		TenantID:    tenant.ID,
		ClerkUserID: clerkUserID,
	})
	if err != nil {
		return Identity{}, fmt.Errorf("resolve user: %w", err)
	}
	if user.TenantID != tenant.ID {
		return Identity{}, ErrTenantMismatch
	}
	if err := tx.Commit(ctx); err != nil {
		return Identity{}, fmt.Errorf("commit identity transaction: %w", err)
	}
	return Identity{
		UserID:     user.ID,
		TenantID:   tenant.ID,
		ClerkOrgID: tenant.ClerkOrgID,
		TenantName: tenant.Name,
	}, nil
}
