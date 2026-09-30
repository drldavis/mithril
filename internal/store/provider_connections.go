package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrProviderConnectionNotFound = errors.New("provider connection not found")

type ProviderCredentialRecord struct {
	Generation        uuid.UUID
	ExternalAccountID *string
	MetaTokenType     *string
	Sealed            credentials.Sealed
	ExpiresAt         *time.Time
}

type ProviderConnectionStore struct {
	queries *Queries
}

func NewProviderConnectionStore(pool *pgxpool.Pool) *ProviderConnectionStore {
	return &ProviderConnectionStore{queries: New(pool)}
}

func (providerStore *ProviderConnectionStore) SaveConnected(
	ctx context.Context,
	tenantID uuid.UUID,
	provider string,
	record ProviderCredentialRecord,
) error {
	err := providerStore.queries.SaveProviderConnection(ctx, SaveProviderConnectionParams{
		TenantID:              tenantID,
		Provider:              provider,
		ExternalAccountID:     nullableText(record.ExternalAccountID),
		CredentialsCiphertext: record.Sealed.Ciphertext,
		CredentialsNonce:      record.Sealed.Nonce,
		EncryptionKeyVersion:  pgtype.Text{String: record.Sealed.KeyID, Valid: true},
		CredentialsExpiresAt:  nullableTimestamp(record.ExpiresAt),
		MetaTokenType:         nullableText(record.MetaTokenType),
	})
	if err != nil {
		return fmt.Errorf("save provider connection: %w", err)
	}
	return nil
}

func (providerStore *ProviderConnectionStore) FindConnected(
	ctx context.Context,
	tenantID uuid.UUID,
	provider string,
) (ProviderCredentialRecord, error) {
	row, err := providerStore.queries.FindProviderConnection(ctx, FindProviderConnectionParams{
		TenantID: tenantID,
		Provider: provider,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ProviderCredentialRecord{}, ErrProviderConnectionNotFound
	}
	if err != nil {
		return ProviderCredentialRecord{}, fmt.Errorf("find provider connection: %w", err)
	}
	if !row.EncryptionKeyVersion.Valid {
		return ProviderCredentialRecord{}, errors.New("connected provider connection is missing an encryption key version")
	}
	return ProviderCredentialRecord{
		ExternalAccountID: textPointer(row.ExternalAccountID),
		Sealed: credentials.Sealed{
			Ciphertext: row.CredentialsCiphertext,
			Nonce:      row.CredentialsNonce,
			KeyID:      row.EncryptionKeyVersion.String,
		},
		ExpiresAt:  timestampPointer(row.CredentialsExpiresAt),
		Generation: row.CredentialGeneration,
	}, nil
}

func (providerStore *ProviderConnectionStore) Disconnect(ctx context.Context, tenantID uuid.UUID, provider string) error {
	rowsAffected, err := providerStore.queries.DisconnectProviderConnection(ctx, DisconnectProviderConnectionParams{
		TenantID: tenantID,
		Provider: provider,
	})
	if err != nil {
		return fmt.Errorf("disconnect provider connection: %w", err)
	}
	if rowsAffected == 0 {
		return ErrProviderConnectionNotFound
	}
	return nil
}

func nullableText(value *string) pgtype.Text {
	if value == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *value, Valid: true}
}

func textPointer(value pgtype.Text) *string {
	if !value.Valid {
		return nil
	}
	copy := value.String
	return &copy
}

func nullableTimestamp(value *time.Time) pgtype.Timestamptz {
	if value == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *value, Valid: true}
}

func timestampPointer(value pgtype.Timestamptz) *time.Time {
	if !value.Valid {
		return nil
	}
	copy := value.Time
	return &copy
}
