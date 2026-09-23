package app_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/drldavis/mithril/internal/app"
	"github.com/drldavis/mithril/internal/config"
)

type availableDatabase struct{}

func (availableDatabase) Ping(context.Context) error { return nil }

func TestApplicationStopsWhenContextIsCanceled(t *testing.T) {
	staticDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("mithril"), 0o600); err != nil {
		t.Fatalf("write test index: %v", err)
	}
	application, err := app.New(config.Serve{
		Port:            0,
		ShutdownTimeout: time.Second,
		StaticDir:       staticDir,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)), availableDatabase{}, nil, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- application.Run(ctx) }()
	cancel()

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not stop within the shutdown deadline")
	}
}
