package service

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/meta"
	"github.com/drldavis/mithril/internal/pagination"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

var ErrReportingSourceIncomplete = errors.New("reporting source incomplete")
var ErrReportingLeadAccess = errors.New("reporting lead access required")

type ReportingRefreshService struct {
	store       *store.ReportingStore
	credentials *ProviderCredentialService
	vault       *credentials.Vault
	meta        *meta.Client
	square      *SquareService
	now         func() time.Time
}

func NewReportingRefreshService(storage *store.ReportingStore, grants *ProviderCredentialService, vault *credentials.Vault, client *meta.Client, square *SquareService, now func() time.Time) *ReportingRefreshService {
	if now == nil {
		now = time.Now
	}
	return &ReportingRefreshService{store: storage, credentials: grants, vault: vault, meta: client, square: square, now: now}
}

func (s *ReportingRefreshService) RefreshDue(ctx context.Context) error {
	tenants, err := s.store.Tenants(ctx)
	if err != nil {
		return reportingServiceError(err)
	}
	var failures []error
	for _, tenant := range tenants {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		state, err := s.store.State(ctx, tenant)
		if err != nil {
			failures = append(failures, reportingServiceError(err))
			continue
		}
		if state.LastAttemptAt != nil && s.now().Sub(*state.LastAttemptAt) < time.Hour {
			continue
		}
		status, _ := reportingFreshness(state, s.now())
		if state.HasComplete() && status == "current" && s.now().Sub(*state.LastCompleteAt) < 24*time.Hour {
			continue
		}
		if err = s.RefreshTenant(ctx, tenant); err != nil && !errors.Is(err, store.ErrReportingBusy) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
func (s *ReportingRefreshService) RefreshTenant(ctx context.Context, tenant uuid.UUID) (err error) {
	defer func() { err = reportingServiceError(err) }()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	ctx = pagination.WithBudget(ctx, 10000)
	return s.store.WithTenantLock(ctx, tenant, func(storage *store.ReportingStore) (runErr error) {
		state, err := storage.State(ctx, tenant)
		if err != nil {
			return ErrServiceUnavailable
		}
		defer func() {
			if runErr != nil && state.Scope.MetaConnectionID != uuid.Nil {
				cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_ = storage.RecordFailedAttempt(cleanup, tenant, state, s.now().UTC(), reportingFailureReason(runErr))
			}
		}()
		if !state.Scope.Ready() || s.meta == nil || s.square == nil || state.MetaStatus != "connected" || state.SquareStatus != "connected" {
			return ErrConnectionNotReady
		}
		upper := s.now().UTC().Truncate(time.Second)
		if state.HasComplete() && upper.Before(state.Checkpoint.AsOf) {
			return ErrReportingSourceIncomplete
		}
		location, err := time.LoadLocation(state.Scope.Timezone)
		if err != nil {
			return ErrReportingSourceIncomplete
		}
		var grant metaCredential
		metadata, err := s.credentials.Load(ctx, tenant, ProviderMeta, &grant)
		if err != nil || expired(metadata.ExpiresAt, upper) {
			return ErrConnectionNotReady
		}
		if metadata.Generation != state.MetaGeneration {
			return store.ErrReportingScopeChanged
		}
		if grant.TokenType != "SYSTEM_USER" {
			return ErrReportingLeadAccess
		}
		pageGrants, pageErr := s.meta.ReportingPageGrants(ctx, grant.AccessToken, grant.ReportingPageIDs)
		if pageErr != nil {
			if errors.Is(pageErr, meta.ErrPermission) {
				return ErrReportingLeadAccess
			}
			return pageErr
		}
		if len(pageGrants) == 0 {
			return ErrReportingLeadAccess
		}
		pages := map[string]string{}
		for _, g := range pageGrants {
			pages[g.PageID] = g.AccessToken
		}
		ads, err := s.meta.ListAdsAndCreatives(ctx, grant.AccessToken, state.Scope.AccountID)
		if err != nil {
			return err
		}
		inputs, err := storage.ReadMatchingInputs(ctx, tenant, state.Scope)
		if err != nil {
			return err
		}
		local := upper.In(location)
		today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location)
		earliestInstant := upper.Add(-90 * 24 * time.Hour)
		firstLocal := earliestInstant.In(location)
		firstDay := time.Date(firstLocal.Year(), firstLocal.Month(), firstLocal.Day(), 0, 0, 0, 0, location)
		if firstDay.Before(earliestInstant) {
			firstDay = firstDay.AddDate(0, 0, 1)
		}
		start, end := firstDay.Format(time.DateOnly), today.AddDate(0, 0, -1).Format(time.DateOnly)
		leadByID := map[string]store.ReportingLead{}
		for _, l := range inputs.Leads {
			leadByID[l.ID] = l
		}
		adByID := map[string]meta.ReportingAd{}
		observedLeads := map[string]meta.AdLead{}
		knownAds := map[string]bool{}
		for _, l := range inputs.Leads {
			if l.AdID != "" {
				knownAds[l.AdID] = true
			}
		}
		for _, ad := range ads {
			adByID[ad.ID] = ad
			if ad.Classification == "unknown" {
				return ErrReportingSourceIncomplete
			}
			if len(ad.FormIDs) == 0 && !knownAds[ad.ID] {
				continue
			}
			token := pages[ad.PageID]
			if token == "" {
				return ErrReportingLeadAccess
			}
			leads, err := s.meta.ListAdLeads(ctx, token, ad.ID, earliestInstant, today)
			if err != nil {
				return err
			}
			for _, l := range leads {
				if previous, ok := observedLeads[l.ID]; ok && !reflect.DeepEqual(previous, l) {
					return ErrReportingSourceIncomplete
				}
				observedLeads[l.ID] = l
				source := "paid_form"
				if l.Organic == nil {
					return ErrReportingSourceIncomplete
				}
				if *l.Organic {
					source = "organic"
				}
				if source == "paid_form" && (l.AdID == "" || l.FormID == "") {
					return ErrReportingSourceIncomplete
				}
				contact := reportingContact{Email: l.Contact.Email, Phone: l.Contact.Phone, Name: l.Contact.Name}
				sealed, err := s.vault.Seal(tenant, leadContactPurpose(state.Scope, l.ID), contact)
				if err != nil {
					return err
				}
				if _, exists := leadByID[l.ID]; !exists && len(leadByID) >= 100000 {
					return ErrReportingSourceIncomplete
				}
				leadByID[l.ID] = store.ReportingLead{ID: l.ID, AdID: l.AdID, FormID: l.FormID, Source: source, SubmittedAt: l.CreatedAt, ObservedAt: upper, Contact: sealed}
			}
		}
		for ad := range knownAds {
			if _, ok := adByID[ad]; !ok {
				return ErrReportingSourceIncomplete
			}
		}
		spend, err := s.meta.ListDailyAdSpend(ctx, grant.AccessToken, state.Scope.AccountID, start, end)
		if err != nil {
			return err
		}
		dailySpend := []store.ReportingSpend{}
		for _, row := range spend {
			ad, ok := adByID[row.AdID]
			if !ok || row.Currency != state.Scope.Currency {
				return ErrReportingSourceIncomplete
			}
			// Historical classification uses the current form setup, as disclosed
			// on the saved report. Each ad/day contributes once, even with multiple forms.
			if len(ad.FormIDs) > 0 {
				dailySpend = append(dailySpend, store.ReportingSpend{AdID: row.AdID, FormID: ad.FormIDs[0], Date: row.Date, Currency: row.Currency, AmountMinor: row.AmountMinor, ObservedAt: upper})
			}
		}
		query := SquareReportingQuery{Upper: upper, ExpectedGeneration: state.SquareGeneration}
		customers := map[string]bool{}
		for _, p := range inputs.Payments {
			if p.CustomerID != "" {
				customers[p.CustomerID] = true
			}
		}
		for id := range customers {
			query.CustomerIDs = append(query.CustomerIDs, id)
		}
		sort.Strings(query.CustomerIDs)
		if state.HasComplete() {
			lower := state.Checkpoint.AsOf.Add(-5 * time.Minute)
			query.UpdatedSince = &lower
			query.KnownLocations = state.Checkpoint.Locations
		}
		batch, err := s.square.CollectReporting(ctx, tenant, query)
		if err != nil {
			return err
		}
		if batch.ConnectionID != state.Scope.SquareConnectionID || batch.MerchantID != state.Scope.MerchantID {
			return store.ErrReportingScopeChanged
		}
		state.SquareGeneration = batch.Generation
		paymentByID := map[string]store.ReportingPayment{}
		for _, p := range inputs.Payments {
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
			if !exists && len(paymentByID)+len(leadByID) >= 100000 {
				return ErrReportingSourceIncomplete
			}
			paymentByID[p.ID] = row
		}
		inputs = store.ReportingInputs{}
		matchingLeads := []matchingLead{}
		matchingPayments := []matchingPayment{}
		for _, l := range leadByID {
			var contact reportingContact
			if len(l.Contact.Ciphertext) > 0 {
				if err := s.vault.Open(tenant, leadContactPurpose(state.Scope, l.ID), l.Contact, &contact); err != nil {
					return err
				}
			}
			inputs.Leads = append(inputs.Leads, l)
			matchingLeads = append(matchingLeads, matchingLead{ReportingLead: l, ContactEvidence: normalizeReportingContact(contact, batch.Country)})
		}
		for _, p := range paymentByID {
			contact := reportingContact{}
			if p.CustomerID != "" {
				raw, ok := batch.Contacts[p.CustomerID]
				if !ok {
					return ErrReportingSourceIncomplete
				}
				contact = normalizeReportingContact(reportingContact{Email: raw.Email(), Phone: raw.Phone(), Name: raw.Name()}, batch.Country)
			}
			sealed, err := s.vault.Seal(tenant, paymentContactPurpose(state.Scope, p.ID), contact)
			if err != nil {
				return err
			}
			p.Contact = sealed
			p.ContactCheckedAt = upper
			inputs.Payments = append(inputs.Payments, p)
			matchingPayments = append(matchingPayments, matchingPayment{ReportingPayment: p, ContactEvidence: contact})
		}
		if len(inputs.Leads)+len(inputs.Payments) > 100000 {
			return ErrReportingSourceIncomplete
		}
		results, err := buildDailyCohortResults(matchingLeads, matchingPayments, location, state.Scope.Currency, upper)
		if err != nil {
			return err
		}
		checkpoint := store.ReportingCheckpoint{Version: 1, Scope: state.Scope, LeadStart: start, LeadEnd: end, SpendStart: start, SpendEnd: end, HistoryStart: time.Unix(0, 0).UTC(), AsOf: upper, Locations: batch.Locations}
		if state.HasComplete() {
			previous := state.Checkpoint
			nextDay, err := time.Parse(time.DateOnly, previous.LeadEnd)
			if err != nil {
				return ErrReportingSourceIncomplete
			}
			if start <= nextDay.AddDate(0, 0, 1).Format(time.DateOnly) {
				checkpoint.LeadStart = min(start, previous.LeadStart)
				checkpoint.SpendStart = min(start, previous.SpendStart)
			}
		}
		return storage.CommitCompleteRefresh(ctx, tenant, store.CompleteReportingRefresh{State: state, Checkpoint: checkpoint, Inputs: inputs, Spend: dailySpend, Results: results, SpendReplaceStart: start, SpendReplaceEnd: end, CompletedAt: s.now().UTC()})
	})
}
func leadContactPurpose(scope store.ReportingScope, id string) string {
	return fmt.Sprintf("reporting-lead:%s:%s:%s", scope.MetaConnectionID, scope.AccountID, id)
}
func paymentContactPurpose(scope store.ReportingScope, id string) string {
	return fmt.Sprintf("reporting-payment:%s:%s:%s", scope.SquareConnectionID, scope.MerchantID, id)
}
func reportingFailureReason(err error) string {
	switch {
	case errors.Is(err, ErrReportingLeadAccess), errors.Is(err, meta.ErrPermission):
		return "lead_access_required"
	case errors.Is(err, ErrConnectionNotReady), errors.Is(err, ErrSquareNotReady), errors.Is(err, ErrSquareAuthorization), errors.Is(err, meta.ErrAuthorization):
		return "connection_unavailable"
	case errors.Is(err, ErrReportingSourceIncomplete), errors.Is(err, pagination.ErrLimit):
		return "source_incomplete"
	default:
		return "refresh_failed"
	}
}

// Public refresh callers receive only stable errors, never database diagnostics.
func reportingServiceError(err error) error {
	if err == nil {
		return nil
	}
	for _, safe := range []error{
		context.Canceled, context.DeadlineExceeded,
		ErrReportingSourceIncomplete, ErrReportingLeadAccess, ErrConnectionNotReady,
		ErrSquareNotReady, ErrSquareAuthorization, ErrSquareUnavailable,
		store.ErrReportingBusy, store.ErrReportingScopeChanged,
		meta.ErrAuthorization, meta.ErrPermission, meta.ErrUnavailable,
	} {
		if errors.Is(err, safe) {
			return safe
		}
	}
	if errors.Is(err, pagination.ErrLimit) {
		return ErrReportingSourceIncomplete
	}
	return ErrServiceUnavailable
}
