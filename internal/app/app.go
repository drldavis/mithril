package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/drldavis/mithril/internal/auth"
	"github.com/drldavis/mithril/internal/background"
	"github.com/drldavis/mithril/internal/config"
	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/database"
	"github.com/drldavis/mithril/internal/handler"
	"github.com/drldavis/mithril/internal/httpapi"
	authmiddleware "github.com/drldavis/mithril/internal/middleware"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
)

type Application struct {
	address             string
	logger              *slog.Logger
	providerCredentials *service.ProviderCredentialService
	router              *echo.Echo
	shutdownTimeout     time.Duration
	supervisor          *background.Supervisor
}

func Serve(ctx context.Context, applicationConfig config.Serve, logger *slog.Logger) error {
	pool, err := database.Open(ctx, applicationConfig.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	providerCredentials := service.NewProviderCredentialService(
		store.NewProviderConnectionStore(pool),
		credentials.NewVault(applicationConfig.CredentialKeyring),
	)
	application, err := New(applicationConfig, logger, pool, protectedRoutes(applicationConfig.ClerkSecretKey, pool), providerCredentials)
	if err != nil {
		return err
	}
	return application.Run(ctx)
}

func New(applicationConfig config.Serve, logger *slog.Logger, databaseHealth interface {
	Ping(context.Context) error
}, protected *httpapi.ProtectedRoutes, providerCredentials *service.ProviderCredentialService,
) (*Application, error) {
	router, err := httpapi.New(databaseHealth, applicationConfig.StaticDir, logger, protected)
	if err != nil {
		return nil, err
	}
	return &Application{
		address:             fmt.Sprintf(":%d", applicationConfig.Port),
		logger:              logger,
		providerCredentials: providerCredentials,
		router:              router,
		shutdownTimeout:     applicationConfig.ShutdownTimeout,
		supervisor:          background.NewSupervisor(logger),
	}, nil
}

func protectedRoutes(clerkSecretKey string, pool *pgxpool.Pool) *httpapi.ProtectedRoutes {
	identityStore := store.NewIdentityStore(pool)
	identityService := service.NewIdentityService(identityStore, auth.NewClerkDirectory(clerkSecretKey))
	authentication := authmiddleware.NewAuthentication(auth.NewClerkVerifier(clerkSecretKey), identityService)
	return &httpapi.ProtectedRoutes{
		Authentication: authentication.Handle,
		Me:             handler.NewMe(),
	}
}

func (application *Application) Run(ctx context.Context) error {
	application.supervisor.Start(ctx)
	serverResult := make(chan error, 1)
	go func() {
		application.logger.InfoContext(ctx, "HTTP server starting", "address", application.address)
		serverResult <- application.router.Start(application.address)
	}()

	select {
	case err := <-serverResult:
		application.supervisor.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), application.shutdownTimeout)
		defer cancel()
		_ = application.supervisor.Wait(waitCtx)
		if err != nil && !httpapi.IsServerClosed(err) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	case <-ctx.Done():
		return application.shutdown()
	}
}

func (application *Application) shutdown() error {
	application.logger.Info("application shutting down")
	application.supervisor.Stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), application.shutdownTimeout)
	defer cancel()

	serverErr := application.router.Shutdown(shutdownCtx)
	loopErr := application.supervisor.Wait(shutdownCtx)
	if errors.Is(loopErr, context.DeadlineExceeded) {
		application.logger.Warn("background loops exceeded shutdown deadline")
	}
	if serverErr != nil || loopErr != nil {
		return errors.Join(serverErr, loopErr)
	}
	application.logger.Info("application stopped")
	return nil
}
