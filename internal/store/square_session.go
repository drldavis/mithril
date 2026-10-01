package store

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"time"

	"github.com/google/uuid"
)

type SquareSession struct {
	tenant      uuid.UUID
	queries     *Queries
	credentials *ProviderConnectionStore
}

func (s *SquareSession) Credentials() *ProviderConnectionStore { return s.credentials }

func (s *SquareStore) WithTenantSession(ctx context.Context, tenant uuid.UUID, wait bool, run func(*SquareSession) error) error {
	acquireCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	conn, err := s.pool.Acquire(acquireCtx)
	if err != nil {
		return ErrSquareStore
	}
	defer conn.Release()
	digest := sha256.Sum256([]byte("square:" + tenant.String()))
	key := int64(binary.BigEndian.Uint64(digest[:8]))
	for {
		var locked bool
		if err = conn.QueryRow(acquireCtx, "SELECT pg_try_advisory_lock($1)", key).Scan(&locked); err != nil {
			return ErrSquareStore
		}
		if locked {
			break
		}
		if !wait {
			return ErrSquareBusy
		}
		select {
		case <-acquireCtx.Done():
			return ErrSquareBusy
		case <-time.After(25 * time.Millisecond):
		}
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var unlocked bool
		if err := conn.QueryRow(cleanup, "SELECT pg_advisory_unlock($1)", key).Scan(&unlocked); err != nil || !unlocked {
			raw := conn.Hijack()
			_ = raw.Close(cleanup)
		}
	}()
	return run(&SquareSession{tenant: tenant, queries: New(conn), credentials: NewProviderConnectionStore(conn)})
}
