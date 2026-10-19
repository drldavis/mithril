package service

import (
	"context"
	"sort"
	"time"

	"github.com/drldavis/mithril/internal/store"
	"github.com/google/uuid"
)

type ReportingReadService struct {
	store *store.ReportingStore
	now   func() time.Time
}

func NewReportingReadService(storage *store.ReportingStore, now func() time.Time) *ReportingReadService {
	if now == nil {
		now = time.Now
	}
	return &ReportingReadService{storage, now}
}

type ReportingSourceImport struct {
	ID          uuid.UUID  `json:"id"`
	Status      string     `json:"status"`
	SubmittedAt time.Time  `json:"submitted_at"`
	CompletedAt *time.Time `json:"completed_at"`
	Reason      *string    `json:"reason"`
}
type ReportingUploadSource struct {
	LatestImport           *ReportingSourceImport `json:"latest_import"`
	LastSuccessfulImportAt *time.Time             `json:"last_successful_import_at"`
	UploadedPeriods        []store.UploadedPeriod `json:"uploaded_periods"`
}
type ReportingSquareSource struct {
	Status                 string     `json:"status"`
	PaymentsCheckedThrough *time.Time `json:"payments_checked_through"`
	Reason                 *string    `json:"reason"`
}
type ReportingSources struct {
	Timezone *string               `json:"timezone"`
	Currency string                `json:"currency"`
	Square   ReportingSquareSource `json:"square"`
	Leads    ReportingUploadSource `json:"leads"`
	Spend    ReportingUploadSource `json:"spend"`
}

func (s *ReportingReadService) Sources(ctx context.Context, tenant uuid.UUID) (ReportingSources, error) {
	saved, err := s.store.UploadedSnapshot(ctx, tenant, false)
	if err != nil {
		return ReportingSources{}, ErrServiceUnavailable
	}
	return reportingSources(saved, s.now()), nil
}
func reportingSources(saved store.UploadedSnapshot, now time.Time) ReportingSources {
	result := ReportingSources{Currency: "USD", Square: uploadedSquareStatus(saved, now), Leads: uploadSource(saved.Imports, "leads"), Spend: uploadSource(saved.Imports, "spend")}
	if saved.Account.Timezone != "" {
		result.Timezone = &saved.Account.Timezone
	}
	return result
}
func uploadSource(imports []store.ReportImportRecord, kind string) ReportingUploadSource {
	result := ReportingUploadSource{UploadedPeriods: []store.UploadedPeriod{}}
	for _, r := range imports {
		if r.Kind != kind {
			continue
		}
		result.LatestImport = &ReportingSourceImport{r.ID, r.Status, r.SubmittedAt, r.CompletedAt, r.Failure}
		if r.Status == "succeeded" {
			result.LastSuccessfulImportAt = r.CompletedAt
			for _, f := range r.Files {
				if f.StartDate != nil && f.EndDate != nil {
					result.UploadedPeriods = append(result.UploadedPeriods, store.UploadedPeriod{StartDate: *f.StartDate, EndDate: *f.EndDate})
				}
			}
		}
	}
	result.UploadedPeriods = mergeUploadedPeriods(result.UploadedPeriods)
	return result
}
func mergeUploadedPeriods(periods []store.UploadedPeriod) []store.UploadedPeriod {
	sorted := append([]store.UploadedPeriod{}, periods...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].StartDate < sorted[j].StartDate })
	result := []store.UploadedPeriod{}
	for _, p := range sorted {
		if len(result) == 0 {
			result = append(result, p)
			continue
		}
		last := &result[len(result)-1]
		end, _ := time.Parse(time.DateOnly, last.EndDate)
		if p.StartDate <= end.AddDate(0, 0, 1).Format(time.DateOnly) {
			last.EndDate = max(last.EndDate, p.EndDate)
		} else {
			result = append(result, p)
		}
	}
	return result
}
func publishedForCurrentMerchant(saved store.UploadedSnapshot) bool {
	p := saved.Account.Published
	return p != nil && p.ConnectionID == saved.SquareConnectionID && p.MerchantID == saved.SquareMerchantID
}
func uploadedSquareStatus(saved store.UploadedSnapshot, now time.Time) ReportingSquareSource {
	result := ReportingSquareSource{Status: "not_started"}
	complete := publishedForCurrentMerchant(saved)
	if complete {
		result.PaymentsCheckedThrough = &saved.Account.Published.AsOf
		result.Status = "current"
	}
	reason := ""
	if saved.SquareConnectionID == uuid.Nil || saved.SquareMerchantID == "" {
		reason = "square_connection_required"
	} else if saved.SquareStatus != "connected" {
		reason = "square_reauthorization_required"
	} else if matchingUploadedFailure(saved) {
		reason = saved.Account.Failure.Reason
		if reason == "" {
			if saved.Account.LastAttemptAt != nil && now.Sub(*saved.Account.LastAttemptAt) < 15*time.Minute {
				result.Status = "processing"
				return result
			}
			reason = "square_refresh_failed"
		}
	} else if complete && now.Sub(saved.Account.Published.AsOf) >= 24*time.Hour {
		reason = "refresh_overdue"
	}
	if reason != "" {
		result.Reason = &reason
		if complete {
			result.Status = "stale"
		} else if saved.Account.LastAttemptAt != nil {
			result.Status = "failed"
		}
	}
	return result
}

func matchingUploadedFailure(saved store.UploadedSnapshot) bool {
	f := saved.Account.Failure
	return f != nil && f.ConnectionID == saved.SquareConnectionID && f.MerchantID == saved.SquareMerchantID && f.Revision == saved.Account.Revision
}
