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

// Uploaded reports use independent source coverage and saved Square matching.
// The legacy Get method remains available to existing Meta reporting callers.
type UploadedLeadMetrics struct {
	Status                    string           `json:"status"`
	Reason                    *string          `json:"reason"`
	VerifiedCount             *int64           `json:"verified_count"`
	ConvertedCount            *int64           `json:"converted_count"`
	ConversionRate            *float64         `json:"conversion_rate"`
	UnverifiedSubmissionCount *int64           `json:"unverified_submission_count"`
	UnverifiedReasons         map[string]int64 `json:"unverified_reasons"`
}
type UploadedMoney struct {
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
}
type UploadedMoneyMetric struct {
	Status string         `json:"status"`
	Reason *string        `json:"reason"`
	Money  *UploadedMoney `json:"money"`
}
type UploadedDateRange struct {
	StartDate *string `json:"start_date"`
	EndDate   *string `json:"end_date"`
	Timezone  *string `json:"timezone"`
}
type UploadedLeadReport struct {
	Label                  string                 `json:"label"`
	DateRange              UploadedDateRange      `json:"date_range"`
	ActualDateRange        *store.UploadedPeriod  `json:"actual_date_range"`
	LeadUploadedPeriods    []store.UploadedPeriod `json:"lead_uploaded_periods"`
	SpendUploadedPeriods   []store.UploadedPeriod `json:"spend_uploaded_periods"`
	PaymentsCheckedThrough *time.Time             `json:"payments_checked_through"`
	ResultsUpdatedAt       *time.Time             `json:"results_updated_at"`
	Leads                  UploadedLeadMetrics    `json:"leads"`
	Spend                  UploadedMoneyMetric    `json:"spend"`
	Revenue                UploadedMoneyMetric    `json:"revenue"`
	Notes                  []string               `json:"notes"`
}

func (s *ReportingReadService) Report(ctx context.Context, tenant uuid.UUID, query LeadReportQuery) (UploadedLeadReport, error) {
	if (query.StartDate != "" || query.EndDate != "") && !validUploadedPeriod(query.StartDate, query.EndDate) {
		return UploadedLeadReport{}, ErrReportingDateRange
	}
	saved, err := s.store.UploadedSnapshot(ctx, tenant, false)
	if err != nil {
		return UploadedLeadReport{}, ErrServiceUnavailable
	}
	missing := "not_uploaded"
	result := UploadedLeadReport{Label: "Results for uploaded leads", LeadUploadedPeriods: uploadSource(saved.Imports, "leads").UploadedPeriods, SpendUploadedPeriods: uploadSource(saved.Imports, "spend").UploadedPeriods, Leads: UploadedLeadMetrics{Status: "unavailable", Reason: &missing, UnverifiedReasons: map[string]int64{}}, Spend: UploadedMoneyMetric{Status: "unavailable", Reason: &missing}, Revenue: UploadedMoneyMetric{Status: "unavailable", Reason: &missing}, Notes: []string{"Results describe uploaded leads, not every lead in your Meta account.", "Revenue includes gross Square payments collected after those leads; recent leads may still convert.", "Available Square history cannot rule out earlier payments outside identifiable records."}}
	if saved.Account.Timezone == "" {
		reason := "timezone_required"
		result.Leads.Reason = &reason
		result.Spend.Reason = &reason
		result.Revenue.Reason = &reason
		return result, nil
	}
	result.DateRange.Timezone = &saved.Account.Timezone
	start, end := query.StartDate, query.EndDate
	if start == "" {
		location, err := time.LoadLocation(saved.Account.Timezone)
		if err != nil {
			return result, ErrServiceUnavailable
		}
		now := s.now().In(location)
		month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, location)
		start = month.AddDate(0, -3, 0).Format(time.DateOnly)
		end = month.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	result.DateRange.StartDate = &start
	result.DateRange.EndDate = &end
	published := publishedForCurrentMerchant(saved)
	coverage := result.LeadUploadedPeriods
	if published {
		coverage = saved.Account.Published.LeadPeriods
		result.PaymentsCheckedThrough = &saved.Account.Published.AsOf
		result.ResultsUpdatedAt = &saved.Account.Published.PublishedAt
	}
	status := uploadedSquareStatus(saved, s.now())
	pendingCoverageReason := "processing"
	if status.Reason != nil && *status.Reason != "refresh_overdue" {
		pendingCoverageReason = *status.Reason
	}
	actualStart, actualEnd := start, end
	if query.StartDate == "" {
		found := false
		for _, p := range coverage {
			a, b := max(start, p.StartDate), min(end, p.EndDate)
			if a <= b {
				actualStart, actualEnd = a, b
				found = true
			}
		}
		if !found {
			if len(coverage) > 0 {
				reason := "outside_uploaded_periods"
				result.Leads.Reason = &reason
				result.Revenue.Reason = &reason
				result.Spend.Reason = &reason
			}
			if published && saved.Account.Published.Revision != saved.Account.Revision {
				for _, period := range result.LeadUploadedPeriods {
					if period.StartDate <= end && period.EndDate >= start {
						result.Leads.Reason = &pendingCoverageReason
						result.Revenue.Reason = &pendingCoverageReason
						break
					}
				}
			}
			return result, nil
		}
	}
	result.ActualDateRange = &store.UploadedPeriod{StartDate: actualStart, EndDate: actualEnd}
	if len(result.SpendUploadedPeriods) > 0 {
		if coversUploadedPeriod(result.SpendUploadedPeriods, actualStart, actualEnd) {
			total := int64(0)
			for _, d := range saved.Spend {
				if d.Date >= actualStart && d.Date <= actualEnd {
					total, err = addReportingMoney(total, d.AmountMinor)
					if err != nil || d.Currency != "USD" {
						return result, ErrServiceUnavailable
					}
				}
			}
			result.Spend = UploadedMoneyMetric{Status: "current", Money: &UploadedMoney{total, "USD"}}
		} else {
			reason := "outside_uploaded_periods"
			result.Spend.Reason = &reason
		}
	}
	if !coversUploadedPeriod(coverage, actualStart, actualEnd) {
		if len(coverage) > 0 {
			reason := "outside_uploaded_periods"
			result.Leads.Reason = &reason
			result.Revenue.Reason = &reason
		}
		if published && saved.Account.Published.Revision != saved.Account.Revision && coversUploadedPeriod(result.LeadUploadedPeriods, actualStart, actualEnd) {
			result.Leads.Reason = &pendingCoverageReason
			result.Revenue.Reason = &pendingCoverageReason
		}
		return result, nil
	}
	reason := status.Reason
	if !published {
		if reason == nil {
			value := "processing"
			reason = &value
		}
		result.Leads.Reason = reason
		result.Revenue.Reason = reason
		return result, nil
	}
	metricStatus := "current"
	if status.Status == "stale" || status.Status == "failed" {
		metricStatus = "stale"
	} else if status.Status == "processing" || saved.Account.Published.Revision != saved.Account.Revision {
		metricStatus = "stale"
		value := "processing"
		reason = &value
	}
	verified, converted, unverified, revenue := int64(0), int64(0), int64(0), int64(0)
	mixed := false
	for _, d := range saved.Results {
		if d.Date < actualStart || d.Date > actualEnd {
			continue
		}
		verified, err = addReportingMoney(verified, d.Verified)
		if err != nil {
			return result, ErrServiceUnavailable
		}
		converted, err = addReportingMoney(converted, d.Converted)
		if err != nil {
			return result, ErrServiceUnavailable
		}
		for why, count := range d.Unverified {
			unverified, err = addReportingMoney(unverified, count)
			if err != nil {
				return result, ErrServiceUnavailable
			}
			result.Leads.UnverifiedReasons[why] += count
		}
		if d.Revenue == nil {
			mixed = true
		} else {
			revenue, err = addReportingMoney(revenue, *d.Revenue)
			if err != nil {
				return result, ErrServiceUnavailable
			}
		}
	}
	result.Leads.Status = metricStatus
	result.Leads.Reason = reason
	result.Leads.VerifiedCount = &verified
	result.Leads.ConvertedCount = &converted
	result.Leads.UnverifiedSubmissionCount = &unverified
	if verified > 0 {
		rate := float64(converted) / float64(verified)
		result.Leads.ConversionRate = &rate
	}
	if mixed {
		value := "mixed_currency"
		result.Revenue.Reason = &value
	} else {
		result.Revenue = UploadedMoneyMetric{Status: metricStatus, Reason: reason, Money: &UploadedMoney{revenue, "USD"}}
	}
	return result, nil
}
func coversUploadedPeriod(periods []store.UploadedPeriod, start, end string) bool {
	for _, p := range periods {
		if p.StartDate <= start && p.EndDate >= end {
			return true
		}
	}
	return false
}
