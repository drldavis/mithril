package config

import (
	"errors"
	"fmt"
	"net/url"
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

type Square struct {
	ApplicationID     string
	ApplicationSecret string
	Environment       string
	RedirectURI       string
}

func (s Square) Enabled() bool { return s.ApplicationID != "" }

type Serve struct {
	ReportingTestMode bool
	Square            Square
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

	square, err := loadSquare(getenv)
	if err != nil {
		return Serve{}, err
	}
	meta, err := loadMeta(getenv, environment(getenv))
	if err != nil {
		return Serve{}, err
	}
	reportingTestMode := false
	if value := strings.TrimSpace(getenv("REPORTING_TEST_MODE")); value != "" {
		reportingTestMode, err = strconv.ParseBool(value)
		if err != nil {
			return Serve{}, errors.New("REPORTING_TEST_MODE must be true or false")
		}
	}
	if reportingTestMode && (environment(getenv) != "development" || square.Environment != "sandbox" || !meta.Configured()) {
		return Serve{}, errors.New("REPORTING_TEST_MODE requires development, Square sandbox and Meta configuration")
	}
	return Serve{
		ReportingTestMode: reportingTestMode, Meta: meta,
		Square:            square,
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

func loadSquare(getenv Getenv) (Square, error) {
	value := Square{ApplicationID: strings.TrimSpace(getenv("SQUARE_APPLICATION_ID")), ApplicationSecret: strings.TrimSpace(getenv("SQUARE_APPLICATION_SECRET")), Environment: strings.TrimSpace(getenv("SQUARE_ENVIRONMENT")), RedirectURI: strings.TrimSpace(getenv("SQUARE_REDIRECT_URI"))}
	if value == (Square{}) {
		return value, nil
	}
	if value.ApplicationID == "" || value.ApplicationSecret == "" || (value.Environment != "sandbox" && value.Environment != "production") {
		return Square{}, errors.New("Square configuration is incomplete or invalid")
	}
	callback, err := url.Parse(value.RedirectURI)
	if err != nil || callback.Host == "" || callback.User != nil || callback.RawQuery != "" || callback.Fragment != "" || callback.Path != "/oauth/square/callback" {
		return Square{}, errors.New("SQUARE_REDIRECT_URI is invalid")
	}
	local := callback.Hostname() == "localhost" || callback.Hostname() == "127.0.0.1" || callback.Hostname() == "::1"
	if callback.Scheme != "https" && !(callback.Scheme == "http" && local && value.Environment == "sandbox" && environment(getenv) == "development") {
		return Square{}, errors.New("Square callback requires HTTPS outside local Sandbox development")
	}
	return value, nil
}
