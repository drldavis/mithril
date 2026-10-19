package service

import (
	"context"
	"reflect"
	"sort"
	"time"

	"github.com/drldavis/mithril/internal/pagination"
	"github.com/drldavis/mithril/internal/square"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

type SquareReportingQuery struct {
	ExpectedGeneration uuid.UUID
	UpdatedSince       *time.Time
	Upper              time.Time
	KnownLocations     []string
	CustomerIDs        []string
}

type SquareReportingBatch struct {
	ConnectionID uuid.UUID
	Generation   uuid.UUID
	MerchantID   string
	Country      string
	Locations    []string
	Payments     []square.Payment
	Contacts     map[string]square.Contact
	AsOf         time.Time
}

func (SquareReportingBatch) String() string { return "[Square reporting batch]" }

// CollectReporting reads provider evidence without changing payments, tracking,
// or reporting checkpoints. Token renewal reuses the normal Square session lock.
func (s *SquareService) CollectReporting(ctx context.Context, tenant uuid.UUID, query SquareReportingQuery) (SquareReportingBatch, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	if query.Upper.IsZero() || query.Upper.After(s.now()) || (query.UpdatedSince != nil && query.UpdatedSince.After(query.Upper)) {
		return SquareReportingBatch{}, ErrSquareInput
	}
	var result SquareReportingBatch
	err := s.store.WithTenantSession(ctx, tenant, true, func(session *store.SquareSession) error {
		connection, err := session.Connection(ctx)
		if err != nil {
			return err
		}
		if query.ExpectedGeneration != uuid.Nil {
			metadata, err := session.Credentials().FindConnected(ctx, tenant, "square")
			if err != nil {
				return err
			}
			if metadata.Generation != query.ExpectedGeneration {
				return store.ErrReportingScopeChanged
			}
		}
		access, err := s.access(ctx, session, tenant)
		if err != nil {
			return err
		}
		result = SquareReportingBatch{ConnectionID: connection.ID, MerchantID: access.merchant, AsOf: query.Upper, Contacts: map[string]square.Contact{}, Payments: []square.Payment{}}
		if err := access.call(ctx, func(token string) error {
			var err error
			result.Country, err = s.client.ReportingCountry(ctx, token)
			return err
		}); err != nil {
			return err
		}
		var locations []string
		if err := access.call(ctx, func(token string) error {
			var err error
			locations, err = s.client.Locations(ctx, token)
			return err
		}); err != nil {
			return err
		}
		previous := map[string]bool{}
		all := map[string]bool{}
		for _, id := range query.KnownLocations {
			if id == "" {
				return ErrSquareInput
			}
			previous[id] = true
			all[id] = true
		}
		for _, id := range locations {
			all[id] = true
		}
		for id := range all {
			result.Locations = append(result.Locations, id)
		}
		sort.Strings(result.Locations)
		customers := map[string]bool{}
		for _, id := range query.CustomerIDs {
			if id == "" {
				return ErrSquareInput
			}
			customers[id] = true
		}
		seenPayments := map[string]square.Payment{}
		pages := 0
		for _, location := range result.Locations {
			lower := query.UpdatedSince
			if !previous[location] {
				lower = nil
			}
			cursor := ""
			seenCursors := map[string]bool{}
			for {
				if pages >= 10000 {
					return ErrSquareUnavailable
				}
				pages++
				if err := pagination.Take(ctx); err != nil {
					return err
				}
				var page square.PaymentPage
				if err := access.call(ctx, func(token string) error {
					var e error
					page, e = s.client.ReportingPayments(ctx, token, location, lower, query.Upper, cursor)
					return e
				}); err != nil {
					return err
				}
				for _, p := range page.Payments {
					if old, ok := seenPayments[p.ID]; ok {
						if !reflect.DeepEqual(old, p) {
							return ErrSquareUnavailable
						}
						continue
					}
					if len(seenPayments) >= 100000 {
						return ErrSquareUnavailable
					}
					seenPayments[p.ID] = p
					// Incremental non-completed observations must invalidate previously saved
					// completed evidence; history needs only completed payments.
					if lower == nil && p.Status != "COMPLETED" {
						continue
					}
					result.Payments = append(result.Payments, p)
					if p.CustomerID != "" {
						customers[p.CustomerID] = true
					}
				}
				if page.Cursor == "" {
					break
				}
				if seenCursors[page.Cursor] {
					return ErrSquareUnavailable
				}
				seenCursors[page.Cursor] = true
				cursor = page.Cursor
			}
		}
		if len(customers) > 100000 {
			return ErrSquareUnavailable
		}
		ids := make([]string, 0, len(customers))
		for id := range customers {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			var contact square.Contact
			if err := access.call(ctx, func(token string) error {
				var err error
				contact, err = s.client.Customer(ctx, token, id)
				return err
			}); err != nil {
				return ErrReportingSourceIncomplete
			}
			result.Contacts[id] = contact
		}
		metadata, err := session.Credentials().FindConnected(ctx, tenant, "square")
		if err != nil {
			return err
		}
		result.Generation = metadata.Generation
		return nil
	})
	if err != nil {
		return SquareReportingBatch{}, squareServiceError(err)
	}
	return result, nil
}
