package background

import (
	"context"
	"github.com/drldavis/mithril/internal/service"
	"log/slog"
	"time"
)

func RunReportImports(ctx context.Context, imports *service.ReportImportService, logger *slog.Logger, ticks <-chan time.Time) error {
	return runReportWork(ctx, imports.ProcessPending, logger, "Report import needs attention", ticks)
}
func RunUploadedReporting(ctx context.Context, reporting *service.UploadedLeadRefreshService, logger *slog.Logger, ticks <-chan time.Time) error {
	return runReportWork(ctx, reporting.RefreshDue, logger, "Uploaded report refresh needs attention", ticks)
}
func runReportWork(ctx context.Context, run func(context.Context) error, logger *slog.Logger, message string, ticks <-chan time.Time) error {
	if ticks == nil {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		if err := run(ctx); err != nil && ctx.Err() == nil {
			logger.WarnContext(ctx, message)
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
