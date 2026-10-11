package service

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/pagination"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

type UploadedLeadRefreshService struct {
	store  *store.ReportingStore
	vault  *credentials.Vault
	square *SquareService
	now    func() time.Time
}

func NewUploadedLeadRefreshService(storage *store.ReportingStore, vault *credentials.Vault, square *SquareService, now func() time.Time) *UploadedLeadRefreshService {
	if now == nil {
		now = time.Now
	}
	return &UploadedLeadRefreshService{storage, vault, square, now}
}
func uploadedRefreshDue(saved store.UploadedSnapshot, now time.Time) bool {
	if len(uploadSource(saved.Imports, "leads").UploadedPeriods) == 0 {
		return false
	}
	a := saved.Account
	if a.LastAttemptAt != nil && matchingUploadedFailure(saved) {
		retryDelay := time.Hour
		if a.Failure.Reason == "" {
			retryDelay = 15 * time.Minute
		}
		if now.Sub(*a.LastAttemptAt) < retryDelay {
			return false
		}
	}
	return !publishedForCurrentMerchant(saved) || a.Published.Revision != a.Revision || a.Failure != nil || now.Sub(a.Published.AsOf) >= 24*time.Hour
}
func (s *UploadedLeadRefreshService) RefreshDue(ctx context.Context) error {
	tenants, err := s.store.UploadedTenants(ctx)
	if err != nil {
		return ErrServiceUnavailable
	}
	var failures []error
	for _, tenant := range tenants {
		saved, e := s.store.UploadedSnapshot(ctx, tenant, false)
		if e != nil {
			failures = append(failures, ErrServiceUnavailable)
			continue
		}
		if uploadedRefreshDue(saved, s.now()) {
			if e = s.RefreshTenant(ctx, tenant); e != nil && !errors.Is(e, store.ErrReportingBusy) && !errors.Is(e, store.ErrReportingScopeChanged) {
				failures = append(failures, e)
			}
		}
	}
	return errors.Join(failures...)
}
func (s *UploadedLeadRefreshService) RefreshTenant(ctx context.Context, tenant uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	ctx = pagination.WithBudget(ctx, 10000)
	err := s.store.WithReportingLock(ctx, tenant, "uploaded-reporting", func(storage *store.ReportingStore) (runErr error) {
		saved, err := storage.UploadedSnapshot(ctx, tenant, true)
		if err != nil {
			return err
		}
		periods := uploadSource(saved.Imports, "leads").UploadedPeriods
		if len(periods) == 0 {
			return nil
		}
		if err = storage.RecordUploadedAttempt(ctx, saved, s.now().UTC(), ""); err != nil {
			return err
		}
		defer func() {
			if runErr == nil || errors.Is(runErr, store.ErrReportingScopeChanged) {
				return
			}
			cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			reason := "square_refresh_failed"
			if saved.SquareConnectionID == uuid.Nil || saved.SquareMerchantID == "" {
				reason = "square_connection_required"
			} else if errors.Is(runErr, ErrSquareAuthorization) || errors.Is(runErr, ErrSquareNotReady) || saved.SquareStatus != "connected" {
				reason = "square_reauthorization_required"
			}
			_ = storage.RecordUploadedAttempt(cleanup, saved, s.now().UTC(), reason)
		}()
		if s.square == nil || saved.SquareConnectionID == uuid.Nil || saved.SquareStatus != "connected" {
			return ErrSquareNotReady
		}
		upper := s.now().UTC().Truncate(time.Second)
		query := SquareReportingQuery{Upper: upper, ExpectedGeneration: saved.SquareGeneration}
		checkpoint := saved.Account.Checkpoint
		if checkpoint != nil && checkpoint.ConnectionID == saved.SquareConnectionID && checkpoint.MerchantID == saved.SquareMerchantID {
			if upper.Before(checkpoint.AsOf) {
				return ErrReportingSourceIncomplete
			}
			lower := checkpoint.AsOf.Add(-5 * time.Minute)
			query.UpdatedSince = &lower
			query.KnownLocations = checkpoint.Locations
		}
		customers := map[string]bool{}
		for _, p := range saved.Payments {
			if p.CustomerID != "" {
				customers[p.CustomerID] = true
			}
		}
		for id := range customers {
			query.CustomerIDs = append(query.CustomerIDs, id)
		}
		sort.Strings(query.CustomerIDs)
		batch, err := s.square.CollectReporting(ctx, tenant, query)
		if err != nil {
			return err
		}
		if batch.ConnectionID != saved.SquareConnectionID || batch.MerchantID != saved.SquareMerchantID {
			return store.ErrReportingScopeChanged
		}
		paymentByID := map[string]store.ReportingPayment{}
		for _, p := range saved.Payments {
			paymentByID[p.ID] = p
		}
		for _, p := range batch.Payments {
			previous, exists := paymentByID[p.ID]
			if p.Status != "COMPLETED" && !exists {
				continue
			}
			if exists && p.UpdatedAt.Before(previous.UpdatedAt) {
				continue
			}
			row := store.ReportingPayment{ID: p.ID, LocationID: p.LocationID, CustomerID: p.CustomerID, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Status: p.Status, TimingBasis: p.ReportingTimingBasis(), Currency: previous.Currency, GrossAmount: previous.GrossAmount, AmountMinor: previous.AmountMinor}
			if p.AmountMoney != nil && p.AmountMoney.Amount != nil {
				row.AmountMinor = *p.AmountMoney.Amount
			}
			if p.TotalMoney != nil && p.TotalMoney.Amount != nil {
				row.GrossAmount = *p.TotalMoney.Amount
				row.Currency = p.TotalMoney.Currency
			}
			if p.CardDetails != nil && p.CardDetails.Timeline != nil {
				row.CapturedAt = p.CardDetails.Timeline.CapturedAt
			}
			paymentByID[p.ID] = row
		}
		matchingLeads := []matchingLead{}
		matchingPayments := []matchingPayment{}
		payments := []store.ReportingPayment{}
		for _, l := range saved.Leads {
			var contact reportingContact
			if err = s.vault.Open(tenant, uploadLeadPurpose(saved.Account.ID, l.ID), l.Contact, &contact); err != nil {
				return err
			}
			matchingLeads = append(matchingLeads, matchingLead{ReportingLead: l, ContactEvidence: normalizeReportingContact(contact, batch.Country)})
		}
		scope := store.ReportingScope{SquareConnectionID: saved.SquareConnectionID, MerchantID: saved.SquareMerchantID}
		for _, p := range paymentByID {
			contact := reportingContact{}
			if p.CustomerID != "" {
				raw, ok := batch.Contacts[p.CustomerID]
				if !ok {
					return ErrReportingSourceIncomplete
				}
				contact = normalizeReportingContact(reportingContact{Email: raw.Email(), Phone: raw.Phone(), Name: raw.Name()}, batch.Country)
			}
			sealed, err := s.vault.Seal(tenant, paymentContactPurpose(scope, p.ID), contact)
			if err != nil {
				return err
			}
			p.Contact = sealed
			p.ContactCheckedAt = upper
			payments = append(payments, p)
			matchingPayments = append(matchingPayments, matchingPayment{ReportingPayment: p, ContactEvidence: contact})
		}
		location, err := time.LoadLocation(saved.Account.Timezone)
		if err != nil {
			return err
		}
		results, err := buildDailyCohortResults(matchingLeads, matchingPayments, location, "USD", upper)
		if err != nil {
			return err
		}
		cp := store.UploadedSquareCheckpoint{Version: 1, ConnectionID: saved.SquareConnectionID, MerchantID: saved.SquareMerchantID, HistoryStart: time.Unix(0, 0).UTC(), AsOf: upper, Locations: batch.Locations}
		header := store.UploadedReportHeader{Version: 1, Revision: saved.Account.Revision, Timezone: saved.Account.Timezone, Currency: "USD", ConnectionID: saved.SquareConnectionID, MerchantID: saved.SquareMerchantID, AsOf: upper, PublishedAt: s.now().UTC(), LeadPeriods: periods}
		return storage.CommitUploadedRefresh(ctx, saved, batch.Generation, payments, results, cp, header)
	})
	return reportingServiceError(err)
}
