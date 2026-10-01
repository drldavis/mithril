package service

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/square"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

var (
	ErrSquareUnavailable      = errors.New("square provider unavailable")
	ErrSquareNotReady         = errors.New("square connection not ready")
	ErrSquareAuthorization    = errors.New("square authorization failed")
	ErrSquareInput            = errors.New("square input invalid")
	ErrSquareNotFound         = errors.New("square payment not found")
	errStaleSquareObservation = errors.New("older square payment observation")
)

type SquareService struct {
	store  *store.SquareStore
	vault  *credentials.Vault
	client *square.Client
	now    func() time.Time
}

func NewSquareService(storage *store.SquareStore, vault *credentials.Vault, client *square.Client, now func() time.Time) *SquareService {
	if now == nil {
		now = time.Now
	}
	return &SquareService{store: storage, vault: vault, client: client, now: now}
}

func (s *SquareService) SyncAll(ctx context.Context) error {
	if s.client == nil {
		return nil
	}
	cleanupErr := s.store.DeleteExpiredAttempts(ctx, s.now())
	tenants, err := s.store.Tenants(ctx)
	if err != nil {
		return errors.Join(cleanupErr, err)
	}
	failures := []error{cleanupErr}
	for _, tenant := range tenants {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.SyncTenant(ctx, tenant); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *SquareService) SyncTenant(ctx context.Context, tenant uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	err := s.store.WithTenantSession(ctx, tenant, false, func(session *store.SquareSession) (runErr error) {
		connection, err := session.Connection(ctx)
		if err != nil {
			return err
		}
		if connection.Status != "connected" {
			return ErrSquareNotReady
		}
		defer func() {
			if runErr != nil {
				cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				runErr = errors.Join(runErr, session.Fail(cleanup))
			}
		}()
		upper := s.now().UTC()
		if connection.Checkpoint != nil && upper.Before(*connection.Checkpoint) {
			return ErrSquareUnavailable
		}
		access, err := s.access(ctx, session, tenant)
		if err != nil {
			return err
		}
		var locations []string
		if err = access.call(ctx, func(token string) error {
			var e error
			locations, e = s.client.Locations(ctx, token)
			return e
		}); err != nil {
			return err
		}
		known := make(map[string]bool)
		for _, id := range connection.LocationIDs {
			known[id] = true
		}
		added := false
		for _, id := range locations {
			if !known[id] {
				added = true
				known[id] = true
			}
		}
		locations = make([]string, 0, len(known))
		for id := range known {
			locations = append(locations, id)
		}
		sort.Strings(locations)
		lower := connection.CreatedAt.Add(-5 * time.Minute)
		if connection.Checkpoint != nil && !connection.SyncFailed && !added {
			lower = connection.Checkpoint.Add(-5 * time.Minute)
		}
		if added {
			if err = session.Locations(ctx, locations); err != nil {
				return err
			}
		}
		rechecks, err := session.Rechecks(ctx)
		if err != nil {
			return err
		}
		assessed := make(map[string]bool)
		pollErr := s.poll(ctx, access, connection, locations, lower, upper, assessed)
		if terminalSquareFailure(ctx, pollErr) {
			return errors.Join(pollErr, ctx.Err())
		}
		var recheckErr error
		for _, id := range rechecks {
			if assessed[id] {
				continue
			}
			var payment square.Payment
			err = access.call(ctx, func(token string) error {
				var e error
				payment, e = s.client.Payment(ctx, token, id)
				return e
			})
			if err == nil {
				_, err = s.assess(ctx, access, connection, payment, liveAssessment)
			} else {
				existing, readErr := session.Payment(ctx, id)
				if readErr != nil {
					return readErr
				}
				setOutcome(&existing, "pending", "customer_lookup_pending")
				if _, saveErr := session.SavePayment(ctx, existing); saveErr != nil {
					return saveErr
				}
			}
			recheckErr = errors.Join(recheckErr, err)
			if terminalSquareFailure(ctx, err) {
				return errors.Join(pollErr, recheckErr, ctx.Err())
			}
		}
		if err = errors.Join(pollErr, recheckErr); err != nil {
			return err
		}
		var name string
		err = access.call(ctx, func(token string) error {
			var e error
			name, e = s.client.MerchantName(ctx, token)
			return e
		})
		if terminalSquareFailure(ctx, err) {
			return errors.Join(err, ctx.Err())
		}
		if err == nil && name != "" {
			if err = session.MerchantName(ctx, name); err != nil {
				return err
			}
		}
		return session.Finish(ctx, upper, s.now().UTC())
	})
	if errors.Is(err, store.ErrSquareBusy) {
		return nil
	}
	return err
}

func terminalSquareFailure(ctx context.Context, err error) bool {
	return ctx.Err() != nil || errors.Is(err, store.ErrSquareStore) ||
		errors.Is(err, ErrProviderCredentialStoreUnavailable) || errors.Is(err, ErrSquareNotReady)
}

func (s *SquareService) poll(ctx context.Context, access *squareAccess, connection store.SquareConnection, locations []string, lower, upper time.Time, assessed map[string]bool) error {
	pages := 0
	for _, location := range locations {
		cursor := ""
		seen := make(map[string]bool)
		for {
			if pages >= 1000 {
				return ErrSquareUnavailable
			}
			pages++
			var page square.PaymentPage
			err := access.call(ctx, func(token string) error {
				var e error
				page, e = s.client.Payments(ctx, token, location, lower, upper, cursor)
				return e
			})
			if err != nil {
				return err
			}
			for _, payment := range page.Payments {
				_, err = s.assess(ctx, access, connection, payment, pollAssessment)
				if errors.Is(err, errStaleSquareObservation) {
					continue
				}
				if err != nil {
					return err
				}
				assessed[payment.ID] = true
			}
			if page.Cursor == "" {
				break
			}
			if seen[page.Cursor] {
				return ErrSquareUnavailable
			}
			seen[page.Cursor] = true
			cursor = page.Cursor
		}
	}
	return nil
}

func squareServiceError(err error) error {
	switch {
	case errors.Is(err, store.ErrSquareNotFound):
		return ErrSquareNotFound
	case errors.Is(err, store.ErrSquareBusy):
		return ErrSquareUnavailable
	case errors.Is(err, store.ErrSquareStore):
		return ErrServiceUnavailable
	default:
		return err
	}
}
