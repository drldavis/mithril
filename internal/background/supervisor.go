package background

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync"
)

type Loop struct {
	Name string
	Run  func(context.Context) error
}

type Supervisor struct {
	logger *slog.Logger
	loops  []Loop

	cancel context.CancelFunc
	done   chan struct{}
	once   sync.Once
}

func NewSupervisor(logger *slog.Logger, loops ...Loop) *Supervisor {
	return &Supervisor{
		logger: logger,
		loops:  loops,
		done:   make(chan struct{}),
	}
}

func (supervisor *Supervisor) Start(parent context.Context) {
	supervisor.once.Do(func() {
		ctx, cancel := context.WithCancel(parent)
		supervisor.cancel = cancel

		var waitGroup sync.WaitGroup
		waitGroup.Add(len(supervisor.loops))
		for _, loop := range supervisor.loops {
			loop := loop
			go func() {
				defer waitGroup.Done()
				runID := newRunID()
				logger := supervisor.logger.With("loop", loop.Name, "run_id", runID)
				logger.InfoContext(ctx, "background loop started")
				if err := loop.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
					logger.ErrorContext(ctx, "background loop stopped with error", "error_type", fmt.Sprintf("%T", err))
				}
				logger.InfoContext(ctx, "background loop stopped")
			}()
		}
		go func() {
			waitGroup.Wait()
			close(supervisor.done)
		}()
	})
}

func (supervisor *Supervisor) Stop() {
	if supervisor.cancel != nil {
		supervisor.cancel()
	}
}

func (supervisor *Supervisor) Wait(ctx context.Context) error {
	select {
	case <-supervisor.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func newRunID() string {
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "unavailable"
	}
	return hex.EncodeToString(random[:])
}
