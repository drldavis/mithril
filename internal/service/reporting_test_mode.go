package service

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/drldavis/mithril/internal/meta"
	"github.com/drldavis/mithril/internal/pagination"
	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

var ErrReportingTestDisabled = errors.New("reporting test mode requires development and Square sandbox")

type ReportingTestResult struct {
	Mode                        string             `json:"mode"`
	AsOf                        time.Time          `json:"as_of"`
	SubmittedLeadCount          int64              `json:"submitted_lead_count"`
	VerifiedLeadCount           int64              `json:"verified_lead_count"`
	ConvertedLeadCount          int64              `json:"converted_lead_count"`
	ConversionRate              *float64           `json:"conversion_rate"`
	UnverifiedSubmissionCount   int64              `json:"unverified_submission_count"`
	UnverifiedSubmissionReasons map[string]int64   `json:"unverified_submission_reasons"`
	MatchedGrossRevenue         *ReportMoney       `json:"matched_gross_revenue"`
	RevenueAvailability         ReportAvailability `json:"revenue_availability"`
	Spend                       *ReportMoney       `json:"spend"`
	SpendAvailability           ReportAvailability `json:"spend_availability"`
	Notes                       []string           `json:"notes"`
}

type ReportingTestService struct {
	store       *store.ReportingStore
	credentials *ProviderCredentialService
	meta        *meta.Client
	square      *SquareService
	environment string
	now         func() time.Time
}

func NewReportingTestService(storage *store.ReportingStore, grants *ProviderCredentialService, client *meta.Client, square *SquareService, environment string, now func() time.Time) *ReportingTestService {
	if now == nil {
		now = time.Now
	}
	return &ReportingTestService{storage, grants, client, square, environment, now}
}

// Run computes an ephemeral test report. It cannot publish facts or freshness.
func (s *ReportingTestService) Run(ctx context.Context, tenant uuid.UUID) (result ReportingTestResult, err error) {
	if s.environment != "development" || s.square == nil || s.square.client == nil || !s.square.client.Sandbox() {
		return result, ErrReportingTestDisabled
	}
	if tenant == uuid.Nil {
		return result, ErrConnectionNotReady
	}
	defer func() {
		if err != nil {
			result = ReportingTestResult{}
			err = reportingServiceError(err)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	ctx = pagination.WithBudget(ctx, 10000)
	state, err := s.store.State(ctx, tenant)
	if err != nil {
		return result, err
	}
	asOf := s.now().UTC()
	if !state.Scope.Ready() || state.MetaStatus != "connected" || state.SquareStatus != "connected" || expired(state.MetaExpiresAt, asOf) || s.meta == nil {
		return result, ErrConnectionNotReady
	}
	var grant metaCredential
	metadata, err := s.credentials.Load(ctx, tenant, ProviderMeta, &grant)
	if err != nil {
		return result, ErrConnectionNotReady
	}
	if metadata.Generation != state.MetaGeneration {
		return result, store.ErrReportingScopeChanged
	}
	if grant.TokenType != "SYSTEM_USER" {
		return result, ErrReportingLeadAccess
	}
	pageGrants, pageErr := s.meta.ReportingPageGrants(ctx, grant.AccessToken, grant.ReportingPageIDs)
	if pageErr != nil {
		if errors.Is(pageErr, meta.ErrPermission) {
			return result, ErrReportingLeadAccess
		}
		return result, pageErr
	}
	if len(pageGrants) == 0 {
		return result, ErrReportingLeadAccess
	}
	leads := []meta.AdLead{}
	seen := map[string]meta.AdLead{}
	for _, page := range pageGrants {
		forms, err := s.meta.ListLeadForms(ctx, page.AccessToken, page.PageID)
		if err != nil {
			return result, err
		}
		for _, formID := range forms {
			rows, err := s.meta.ListTestLeads(ctx, page.AccessToken, page.PageID, formID, asOf)
			if err != nil {
				return result, err
			}
			for _, lead := range rows {
				if old, exists := seen[lead.ID]; exists {
					if !reflect.DeepEqual(old, lead) {
						return result, ErrReportingSourceIncomplete
					}
					continue
				}
				if len(leads) >= 100000 {
					return result, ErrReportingSourceIncomplete
				}
				seen[lead.ID] = lead
				leads = append(leads, lead)
			}
		}
	}
	batch, err := s.square.CollectReporting(ctx, tenant, SquareReportingQuery{Upper: asOf, ExpectedGeneration: state.SquareGeneration})
	if err != nil {
		return result, err
	}
	if len(leads)+len(batch.Payments) > 100000 {
		return result, ErrReportingSourceIncomplete
	}
	location, err := time.LoadLocation(state.Scope.Timezone)
	if err != nil {
		return result, ErrReportingSourceIncomplete
	}
	matchingLeads := make([]matchingLead, 0, len(leads))
	for _, l := range leads {
		// Only this in-memory adapter treats explicit test-edge submissions as matchable.
		// It never writes the source label or invents a paid ad association.
		matchingLeads = append(matchingLeads, matchingLead{ReportingLead: store.ReportingLead{ID: l.ID, FormID: l.FormID, Source: "paid_form", SubmittedAt: l.CreatedAt}, ContactEvidence: normalizeReportingContact(reportingContact{Email: l.Contact.Email, Phone: l.Contact.Phone, Name: l.Contact.Name}, batch.Country)})
	}
	payments := make([]matchingPayment, 0, len(batch.Payments))
	for _, p := range batch.Payments {
		if p.Status != "COMPLETED" {
			continue
		}
		contact := reportingContact{}
		if p.CustomerID != "" {
			raw, ok := batch.Contacts[p.CustomerID]
			if !ok {
				return result, ErrReportingSourceIncomplete
			}
			contact = normalizeReportingContact(reportingContact{Email: raw.Email(), Phone: raw.Phone(), Name: raw.Name()}, batch.Country)
		}
		row := store.ReportingPayment{ID: p.ID, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Status: p.Status, TimingBasis: p.ReportingTimingBasis(), Currency: p.TotalMoney.Currency, GrossAmount: *p.TotalMoney.Amount}
		if p.CardDetails != nil && p.CardDetails.Timeline != nil {
			row.CapturedAt = p.CardDetails.Timeline.CapturedAt
		}
		payments = append(payments, matchingPayment{ReportingPayment: row, ContactEvidence: contact})
	}
	days, err := buildDailyCohortResults(matchingLeads, payments, location, state.Scope.Currency, asOf)
	if err != nil {
		return result, err
	}
	current, err := s.store.State(ctx, tenant)
	if err != nil {
		return result, err
	}
	if current.Scope != state.Scope || current.MetaGeneration != state.MetaGeneration || current.SquareGeneration != batch.Generation || batch.ConnectionID != state.Scope.SquareConnectionID || batch.MerchantID != state.Scope.MerchantID || current.MetaStatus != "connected" || current.SquareStatus != "connected" || expired(current.MetaExpiresAt, s.now()) || expired(current.SquareExpiresAt, s.now()) {
		return result, store.ErrReportingScopeChanged
	}
	result = ReportingTestResult{Mode: "test", AsOf: asOf, SubmittedLeadCount: int64(len(leads)), UnverifiedSubmissionReasons: map[string]int64{}, RevenueAvailability: ReportAvailability{Status: "current"}, SpendAvailability: ReportAvailability{Status: "unavailable", Reason: "test_mode"}, Notes: []string{"TEST ONLY: Meta test leads matched to Square sandbox payments. Includes today's submissions; no normal reporting data or freshness is changed. Ad spend is not simulated."}}
	revenue := int64(0)
	mixed := false
	for _, day := range days {
		result.VerifiedLeadCount += day.Verified
		result.ConvertedLeadCount += day.Converted
		for reason, count := range day.Unverified {
			result.UnverifiedSubmissionCount += count
			result.UnverifiedSubmissionReasons[reason] += count
		}
		if day.Revenue == nil {
			mixed = true
		} else {
			revenue, err = addReportingMoney(revenue, *day.Revenue)
			if err != nil {
				return result, err
			}
		}
	}
	if result.VerifiedLeadCount > 0 {
		rate := float64(result.ConvertedLeadCount) / float64(result.VerifiedLeadCount)
		result.ConversionRate = &rate
	}
	if mixed {
		result.RevenueAvailability = ReportAvailability{Status: "unavailable", Reason: "mixed_currency"}
	} else {
		result.MatchedGrossRevenue = &ReportMoney{AmountMinor: revenue, Currency: state.Scope.Currency}
	}
	return result, nil
}

// Tenants uses the same connected-account selection as normal reporting.
func (s *ReportingTestService) Tenants(ctx context.Context) ([]uuid.UUID, error) {
	tenants, err := s.store.Tenants(ctx)
	return tenants, reportingServiceError(err)
}
