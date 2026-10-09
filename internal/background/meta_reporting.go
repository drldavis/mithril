package background

import (
	"context"
	"log/slog"
	"time"

	"github.com/drldavis/mithril/internal/service"
)

func RunMetaReporting(ctx context.Context, reporting *service.ReportingRefreshService, logger *slog.Logger, ticks <-chan time.Time) error {
	if ticks == nil {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		if err := reporting.RefreshDue(ctx); err != nil && ctx.Err() == nil {
			logger.WarnContext(ctx, "Meta reporting refresh needs attention")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case _, ok := <-ticks:
			if !ok {
				return nil
			}
		}
	}
}

// RunMetaReportingTest prints transient aggregate results for manual testing.
// It never advances the normal report's checkpoint or freshness.
func RunMetaReportingTest(ctx context.Context, reporting *service.ReportingTestService, logger *slog.Logger, ticks <-chan time.Time) error {
	if ticks == nil {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		tenants, err := reporting.Tenants(ctx)
		if err != nil && ctx.Err() == nil {
			logger.WarnContext(ctx, "TEST reporting unavailable")
		}
		for _, tenant := range tenants {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			result, err := reporting.Run(ctx, tenant)
			if err != nil {
				if ctx.Err() == nil {
					logger.WarnContext(ctx, "TEST reporting needs attention", "tenant_id", tenant, "reason", err.Error())
				}
				continue
			}
			var rate, revenue any
			if result.ConversionRate != nil {
				rate = *result.ConversionRate
			}
			if result.MatchedGrossRevenue != nil {
				revenue = *result.MatchedGrossRevenue
			}
			logger.InfoContext(ctx, "TEST reporting result", "tenant_id", tenant, "mode", result.Mode,
				"as_of", result.AsOf, "submitted_lead_count", result.SubmittedLeadCount,
				"verified_lead_count", result.VerifiedLeadCount, "converted_lead_count", result.ConvertedLeadCount,
				"conversion_rate", rate, "unverified_submission_count", result.UnverifiedSubmissionCount,
				"unverified_reasons", result.UnverifiedSubmissionReasons, "matched_gross_revenue", revenue,
				"revenue_status", result.RevenueAvailability.Status, "revenue_reason", result.RevenueAvailability.Reason,
				"spend_status", result.SpendAvailability.Status, "spend_reason", result.SpendAvailability.Reason)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case _, ok := <-ticks:
			if !ok {
				return nil
			}
		}
	}
}
