package main

import (
	"errors"
	"log/slog"
	"os"

	"github.com/drldavis/mithril/internal/config"
	"github.com/drldavis/mithril/internal/logging"
	"github.com/drldavis/mithril/internal/migrations"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("migration failed", "error", err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	if len(arguments) != 0 {
		return errors.New("usage: migrate")
	}
	if err := config.LoadLocalEnvironment(); err != nil {
		return err
	}

	migrationConfig, err := config.LoadMigrate(os.Getenv)
	if err != nil {
		return err
	}
	logger := logging.New(migrationConfig.Environment)
	slog.SetDefault(logger)
	return migrations.Up(migrationConfig.DatabaseURL, migrationConfig.MigrationsDir)
}
