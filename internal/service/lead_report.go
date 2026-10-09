package service

import (
	"context"
	"errors"
	"time"

	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

var ErrReportingDateRange = errors.New("invalid reporting date range")

type LeadReportQuery struct{ StartDate, EndDate string }
type LeadReportRange struct{ StartDate, EndDate string }
type ReportAvailability struct {
	Status string
	Reason string
}
type ReportMoney struct {
	AmountMinor int64
	Currency    string
}
type LeadReport struct {
	Notes                                                          []string
	RequestedRange                                                 LeadReportRange
	ActualRange                                                    *LeadReportRange
	Timezone                                                       string
	VerifiedCoverageStart                                          string
	AsOf, LastCompleteAt                                           *time.Time
	ConversionAvailability, SpendAvailability, RevenueAvailability ReportAvailability
	VerifiedLeadCount, ConvertedLeadCount                          *int64
	ConversionRate                                                 *float64
	UnverifiedSubmissionCount                                      *int64
	UnverifiedSubmissionReasons                                    map[string]int64
	Spend, MatchedGrossRevenue                                     *ReportMoney
}
type LeadReportService struct {
	store *store.ReportingStore
	now   func() time.Time
}

func NewLeadReportService(storage *store.ReportingStore, now func() time.Time) *LeadReportService {
	if now == nil {
		now = time.Now
	}
	return &LeadReportService{store: storage, now: now}
}

func reportingFreshness(state store.ReportingState, now time.Time) (string, string) {
	failure := ""
	if state.FailureScope != nil && *state.FailureScope == state.Scope {
		failure = state.FailureReason
	}
	if !state.HasComplete() {
		if failure != "" {
			return "failed", failure
		}
		return "not_started", ""
	}
	if state.MetaStatus != "connected" || state.SquareStatus != "connected" || expired(state.MetaExpiresAt, now) || expired(state.SquareExpiresAt, now) {
		return "stale", "connection_unavailable"
	}
	if failure != "" {
		return "stale", failure
	}
	if now.Sub(*state.LastCompleteAt) > 36*time.Hour {
		return "stale", "refresh_overdue"
	}
	return "current", ""
}
func (s *LeadReportService) Get(ctx context.Context, tenant uuid.UUID, query LeadReportQuery) (LeadReport, error) {
	if (query.StartDate == "") != (query.EndDate == "") {
		return LeadReport{}, ErrReportingDateRange
	}
	if query.StartDate != "" {
		first, e1 := time.Parse(time.DateOnly, query.StartDate)
		last, e2 := time.Parse(time.DateOnly, query.EndDate)
		if e1 != nil || e2 != nil || last.Before(first) {
			return LeadReport{}, ErrReportingDateRange
		}
	}
	saved, err := s.store.ReadCompleteReport(ctx, tenant)
	if err != nil {
		return LeadReport{}, ErrServiceUnavailable
	}
	state := saved.State
	result := LeadReport{Timezone: state.Scope.Timezone, RequestedRange: LeadReportRange{query.StartDate, query.EndDate}, UnverifiedSubmissionReasons: map[string]int64{}}
	unavailable := ReportAvailability{Status: "unavailable", Reason: "source_incomplete"}
	result.ConversionAvailability, result.SpendAvailability, result.RevenueAvailability = unavailable, unavailable, unavailable
	location, err := time.LoadLocation(state.Scope.Timezone)
	if state.Scope.Timezone == "" || err != nil {
		return result, nil
	}
	if query.StartDate == "" {
		local := s.now().In(location)
		month := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, location)
		result.RequestedRange = LeadReportRange{month.AddDate(0, -3, 0).Format(time.DateOnly), month.AddDate(0, 0, -1).Format(time.DateOnly)}
	}
	status, reason := reportingFreshness(state, s.now())
	if !state.HasComplete() {
		if reason != "" {
			result.ConversionAvailability.Reason = reason
			result.SpendAvailability.Reason = reason
			result.RevenueAvailability.Reason = reason
		}
		return result, nil
	}
	result.Notes = []string{"Historical reporting uses each ad’s current form settings. Past changes to those settings may affect the results."}
	checkpoint := state.Checkpoint
	result.LastCompleteAt = state.LastCompleteAt
	asOf := checkpoint.AsOf
	result.AsOf = &asOf
	result.VerifiedCoverageStart = checkpoint.LeadStart
	start, end := result.RequestedRange.StartDate, result.RequestedRange.EndDate
	coverageStart := max(checkpoint.LeadStart, checkpoint.SpendStart)
	coverageEnd := min(checkpoint.LeadEnd, checkpoint.SpendEnd)
	if query.StartDate == "" {
		start = max(start, coverageStart)
		end = min(end, coverageEnd)
	}
	if start > end || start < coverageStart || end > coverageEnd {
		return result, nil
	}
	result.ActualRange = &LeadReportRange{start, end}
	availability := ReportAvailability{Status: status, Reason: reason}
	result.ConversionAvailability, result.SpendAvailability, result.RevenueAvailability = availability, availability, availability
	verified, converted, unverified, revenue, spend := int64(0), int64(0), int64(0), int64(0), int64(0)
	mixed := false
	for _, row := range saved.Results {
		if row.Date < start || row.Date > end {
			continue
		}
		verified += row.Verified
		converted += row.Converted
		for why, count := range row.Unverified {
			unverified += count
			result.UnverifiedSubmissionReasons[why] += count
		}
		if row.Revenue == nil {
			mixed = true
		} else {
			revenue, err = addReportingMoney(revenue, *row.Revenue)
			if err != nil {
				return LeadReport{}, ErrServiceUnavailable
			}
		}
	}
	for _, row := range saved.Spend {
		if row.Date < start || row.Date > end {
			continue
		}
		if row.Currency != state.Scope.Currency {
			return LeadReport{}, ErrServiceUnavailable
		}
		spend, err = addReportingMoney(spend, row.AmountMinor)
		if err != nil {
			return LeadReport{}, ErrServiceUnavailable
		}
	}
	result.VerifiedLeadCount = &verified
	result.ConvertedLeadCount = &converted
	result.UnverifiedSubmissionCount = &unverified
	if verified > 0 {
		rate := float64(converted) / float64(verified)
		result.ConversionRate = &rate
	}
	result.Spend = &ReportMoney{spend, state.Scope.Currency}
	if mixed {
		result.RevenueAvailability = ReportAvailability{Status: "unavailable", Reason: "mixed_currency"}
	} else {
		result.MatchedGrossRevenue = &ReportMoney{revenue, state.Scope.Currency}
	}
	return result, nil
}
