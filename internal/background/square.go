package background

import (
	"context"
	"log/slog"
	"time"

	"github.com/drldavis/mithril/internal/service"
)

// RunSquare accepts a clock channel for deterministic scheduling at the time boundary.
func RunSquare(ctx context.Context, square *service.SquareService, logger *slog.Logger, ticks <-chan time.Time) error {
	if ticks == nil {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		if err := square.SyncAll(ctx); err != nil && ctx.Err() == nil {
			logger.WarnContext(ctx, "Square synchronization needs attention")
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
