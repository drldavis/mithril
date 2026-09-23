package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/drldavis/mithril/internal/app"
	"github.com/drldavis/mithril/internal/config"
	"github.com/drldavis/mithril/internal/logging"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("mithril stopped", "error", err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	if len(arguments) != 0 {
		return errors.New("usage: mithril")
	}
	if err := config.LoadLocalEnvironment(); err != nil {
		return err
	}

	applicationConfig, err := config.LoadServe(os.Getenv)
	if err != nil {
		return err
	}
	logger := logging.New(applicationConfig.Environment)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return app.Serve(ctx, applicationConfig, logger)
}
