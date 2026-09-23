package background_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/background"
)

func TestSupervisorStopsCooperativeLoop(t *testing.T) {
	started := make(chan struct{})
	supervisor := background.NewSupervisor(discardLogger(), background.Loop{
		Name: "test-loop",
		Run: func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	supervisor.Start(context.Background())
	<-started
	supervisor.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := supervisor.Wait(ctx); err != nil {
		t.Fatalf("Wait() error = %v, want clean completion", err)
	}
}

func TestSupervisorWaitHonorsDeadline(t *testing.T) {
	release := make(chan struct{})
	supervisor := background.NewSupervisor(discardLogger(), background.Loop{
		Name: "blocked-loop",
		Run: func(context.Context) error {
			<-release
			return nil
		},
	})
	supervisor.Start(context.Background())
	supervisor.Stop()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := supervisor.Wait(ctx); err == nil {
		t.Fatal("Wait() error = nil, want deadline error")
	}
	close(release)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
