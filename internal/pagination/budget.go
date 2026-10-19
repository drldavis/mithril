// Package pagination bounds collections across one provider refresh attempt.
package pagination

import (
	"context"
	"errors"
	"sync/atomic"
)

var ErrLimit = errors.New("provider page limit exceeded")

type budgetKey struct{}
type budget struct{ remaining atomic.Int64 }

func WithBudget(ctx context.Context, pages int64) context.Context {
	b := &budget{}
	b.remaining.Store(pages)
	return context.WithValue(ctx, budgetKey{}, b)
}

// Take counts a requested page. Ordinary calls without an attempt budget retain
// their client-specific limits.
func Take(ctx context.Context) error {
	b, ok := ctx.Value(budgetKey{}).(*budget)
	if ok && b.remaining.Add(-1) < 0 {
		return ErrLimit
	}
	return nil
}
