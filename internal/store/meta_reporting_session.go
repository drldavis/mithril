package store

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrReportingBusy = errors.New("reporting refresh already running")

func (s *ReportingStore) WithTenantLock(ctx context.Context, tenant uuid.UUID, run func(*ReportingStore) error) error {
	return s.WithReportingLock(ctx, tenant, "meta-reporting", run)
}

func (s *ReportingStore) WithReportingLock(ctx context.Context, tenant uuid.UUID, purpose string, run func(*ReportingStore) error) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	digest := sha256.Sum256([]byte(purpose + ":" + tenant.String()))
	key := int64(binary.BigEndian.Uint64(digest[:8]))
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, key).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return ErrReportingBusy
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var released bool
		if err := conn.QueryRow(cleanup, `SELECT pg_advisory_unlock($1)`, key).Scan(&released); err != nil || !released {
			raw := conn.Hijack()
			_ = raw.Close(cleanup)
		}
	}()
	// Publication uses the same connection that owns the lock. Losing the
	// database session therefore cannot let this run publish without its lock.
	return run(&ReportingStore{db: conn})
}
