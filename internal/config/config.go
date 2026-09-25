package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/drldavis/mithril/internal/credentials"
	"github.com/joho/godotenv"
)

const (
	defaultMigrationsDir = "db/migrations"
	defaultPort          = 8080
	defaultShutdown      = 10 * time.Second
	defaultStaticDir     = "web/dist"
)

type Getenv func(string) string

type Serve struct {
	Meta              Meta
	ClerkSecretKey    string
	CredentialKeyring credentials.Keyring
	DatabaseURL       string
	Environment       string
	Port              int
	ShutdownTimeout   time.Duration
	StaticDir         string
}

type Migrate struct {
	DatabaseURL   string
	Environment   string
	MigrationsDir string
}

func LoadLocalEnvironment() error {
	if err := godotenv.Load(".env.local"); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return errors.New("load .env.local")
	}
	return nil
}

func LoadServe(getenv Getenv) (Serve, error) {
	databaseURL := strings.TrimSpace(getenv("DATABASE_URL"))
	if databaseURL == "" {
		return Serve{}, errors.New("DATABASE_URL is required")
	}
	clerkSecretKey := strings.TrimSpace(getenv("CLERK_SECRET_KEY"))
	if clerkSecretKey == "" {
		return Serve{}, errors.New("CLERK_SECRET_KEY is required")
	}
	credentialKeyring, err := credentials.ParseKeyring(
		strings.TrimSpace(getenv("CREDENTIAL_ENCRYPTION_ACTIVE_KEY_ID")),
		getenv("CREDENTIAL_ENCRYPTION_KEYS"),
	)
	if err != nil {
		return Serve{}, err
	}

	port, err := parsePort(getenv("PORT"))
	if err != nil {
		return Serve{}, err
	}

	staticDir := strings.TrimSpace(getenv("STATIC_DIR"))
	if staticDir == "" {
		staticDir = defaultStaticDir
	}

	meta, err := loadMeta(getenv, environment(getenv))
	if err != nil {
		return Serve{}, err
	}
	return Serve{
		Meta:              meta,
		ClerkSecretKey:    clerkSecretKey,
		CredentialKeyring: credentialKeyring,
		DatabaseURL:       databaseURL,
		Environment:       environment(getenv),
		Port:              port,
		ShutdownTimeout:   defaultShutdown,
		StaticDir:         staticDir,
	}, nil
}

func LoadMigrate(getenv Getenv) (Migrate, error) {
	databaseURL := strings.TrimSpace(getenv("DATABASE_URL"))
	if databaseURL == "" {
		return Migrate{}, errors.New("DATABASE_URL is required")
	}
	migrationsDir := strings.TrimSpace(getenv("MIGRATIONS_DIR"))
	if migrationsDir == "" {
		migrationsDir = defaultMigrationsDir
	}
	return Migrate{
		DatabaseURL:   databaseURL,
		Environment:   environment(getenv),
		MigrationsDir: migrationsDir,
	}, nil
}

func environment(getenv Getenv) string {
	value := strings.TrimSpace(getenv("APP_ENV"))
	if value == "" {
		return "development"
	}
	return value
}

func parsePort(value string) (int, error) {
	if strings.TrimSpace(value) == "" {
		return defaultPort, nil
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("PORT must be an integer between 1 and 65535")
	}
	return port, nil
}
