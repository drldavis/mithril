package app_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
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
	}, slog.New(slog.NewTextHandler(io.Discard, nil)), app.Dependencies{
		DatabaseHealth: availableDatabase{},
	})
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

type cancelableDatabase struct {
	canceled chan struct{}
	once     sync.Once
	started  chan struct{}
}

func (database *cancelableDatabase) Ping(ctx context.Context) error {
	database.once.Do(func() { close(database.started) })
	<-ctx.Done()
	close(database.canceled)
	return ctx.Err()
}

func (database *cancelableDatabase) Close() {
	<-database.canceled
}

func TestApplicationCancelsOutstandingDatabaseRequestBeforeClosingPool(t *testing.T) {
	staticDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("mithril"), 0o600); err != nil {
		t.Fatalf("write test index: %v", err)
	}
	port := availablePort(t)
	database := &cancelableDatabase{started: make(chan struct{}), canceled: make(chan struct{})}
	application, err := app.New(config.Serve{
		Port:            port,
		ShutdownTimeout: time.Second,
		StaticDir:       staticDir,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)), app.Dependencies{
		CloseDatabase:  database.Close,
		DatabaseHealth: database,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	runResult := make(chan error, 1)
	go func() { runResult <- application.Run(ctx) }()
	waitForServer(t, port)
	requestResult := make(chan error, 1)
	go func() {
		response, requestErr := (&http.Client{Timeout: 2 * time.Second}).Get("http://127.0.0.1:" + strconv.Itoa(port) + "/health")
		if response != nil {
			_ = response.Body.Close()
		}
		requestResult <- requestErr
	}()
	select {
	case <-database.started:
	case <-time.After(time.Second):
		t.Fatal("database request did not start")
	}
	cancel()

	select {
	case err := <-runResult:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() waited beyond the shutdown deadline")
	}
	select {
	case <-database.canceled:
	case <-time.After(time.Second):
		t.Fatal("outstanding database request was not canceled")
	}
	select {
	case <-requestResult:
	case <-time.After(2 * time.Second):
		t.Fatal("HTTP request did not finish")
	}
}

func TestApplicationBoundsNonCooperativeDatabaseClose(t *testing.T) {
	staticDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("mithril"), 0o600); err != nil {
		t.Fatalf("write test index: %v", err)
	}
	releaseClose := make(chan struct{})
	t.Cleanup(func() { close(releaseClose) })
	application, err := app.New(config.Serve{
		Port:            0,
		ShutdownTimeout: 50 * time.Millisecond,
		StaticDir:       staticDir,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)), app.Dependencies{
		CloseDatabase:  func() { <-releaseClose },
		DatabaseHealth: availableDatabase{},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { result <- application.Run(ctx) }()
	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Run() error = %v, want context deadline exceeded", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run() waited indefinitely for database close")
	}
}

func availablePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve test port: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatalf("release test port: %v", err)
	}
	return port
}

func waitForServer(t *testing.T, port int) {
	t.Helper()
	address := "127.0.0.1:" + strconv.Itoa(port)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		connection, err := net.DialTimeout("tcp", address, 20*time.Millisecond)
		if err == nil {
			_ = connection.Close()
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("application did not listen on %s", address)
}
