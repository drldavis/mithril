package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/drldavis/mithril/internal/auth"
	"github.com/drldavis/mithril/internal/background"
	"github.com/drldavis/mithril/internal/config"
	"github.com/drldavis/mithril/internal/credentials"
	"github.com/drldavis/mithril/internal/database"
	"github.com/drldavis/mithril/internal/handler"
	"github.com/drldavis/mithril/internal/httpapi"
	"github.com/drldavis/mithril/internal/meta"
	authmiddleware "github.com/drldavis/mithril/internal/middleware"
	"github.com/drldavis/mithril/internal/service"
	"github.com/drldavis/mithril/internal/square"
	"github.com/drldavis/mithril/internal/store"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v4"
)

type Application struct {
	address             string
	closeDatabase       func()
	logger              *slog.Logger
	providerCredentials *service.ProviderCredentialService
	router              *echo.Echo
	shutdownTimeout     time.Duration
	supervisor          *background.Supervisor
}

type Dependencies struct {
	CloseDatabase       func()
	DatabaseHealth      handler.DatabaseHealth
	ProtectedRoutes     *httpapi.ProtectedRoutes
	ProviderCredentials *service.ProviderCredentialService
	PublicRoutes        httpapi.PublicRoutes
	BackgroundLoops     []background.Loop
}

func Serve(ctx context.Context, applicationConfig config.Serve, logger *slog.Logger) error {
	pool, err := database.Open(ctx, applicationConfig.DatabaseURL)
	if err != nil {
		return err
	}
	providerCredentials := service.NewProviderCredentialService(
		store.NewProviderConnectionStore(pool),
		credentials.NewVault(applicationConfig.CredentialKeyring),
	)

	squareStore := store.NewSquareStore(pool)
	var squareClient *square.Client
	if applicationConfig.Square.Enabled() {
		cfg := applicationConfig.Square
		squareClient = square.NewClient(square.Options{ApplicationID: cfg.ApplicationID, ApplicationSecret: cfg.ApplicationSecret, Environment: cfg.Environment, RedirectURI: cfg.RedirectURI})
	}
	squareService := service.NewSquareService(squareStore, credentials.NewVault(applicationConfig.CredentialKeyring), squareClient, nil)
	squareHandler := handler.NewSquare(squareService)
	routes := protectedRoutes(applicationConfig.ClerkSecretKey, pool)
	addMetaRoutes(routes, applicationConfig.Meta, pool, providerCredentials)
	routes.Square = squareHandler
	routes.Connections = handler.NewConnections(service.NewConnectionsService(squareStore, store.NewMetaConnectionStore(pool), nil))
	var loops []background.Loop
	if squareClient != nil {
		loops = append(loops, background.Loop{Name: "square", Run: func(ctx context.Context) error { return background.RunSquare(ctx, squareService, logger, nil) }})
	}
	if squareClient != nil && applicationConfig.Meta.Configured() {
		cfg := applicationConfig.Meta
		metaClient := meta.NewClient(meta.Config{AppID: cfg.AppID, AppSecret: cfg.AppSecret, LoginConfigID: cfg.LoginConfigID, PartnerBusinessID: cfg.PartnerBusinessID, PartnerSystemUserToken: cfg.PartnerSystemUserToken, RedirectURI: cfg.RedirectURI})
		if applicationConfig.ReportingTestMode {
			reporting := service.NewReportingTestService(store.NewReportingStore(pool), providerCredentials, metaClient, squareService, applicationConfig.Environment, nil)
			loops = append(loops, background.Loop{Name: "meta-reporting-test", Run: func(ctx context.Context) error { return background.RunMetaReportingTest(ctx, reporting, logger, nil) }})
		} else {
			reporting := service.NewReportingRefreshService(store.NewReportingStore(pool), providerCredentials, credentials.NewVault(applicationConfig.CredentialKeyring), metaClient, squareService, nil)
			loops = append(loops, background.Loop{Name: "meta-reporting", Run: func(ctx context.Context) error { return background.RunMetaReporting(ctx, reporting, logger, nil) }})
		}
	}
	application, err := New(applicationConfig, logger, Dependencies{
		CloseDatabase:       pool.Close,
		DatabaseHealth:      pool,
		ProtectedRoutes:     routes,
		PublicRoutes:        httpapi.PublicRoutes{Square: squareHandler, Waitlist: handler.NewWaitlist(store.New(pool))},
		BackgroundLoops:     loops,
		ProviderCredentials: providerCredentials,
	})
	if err != nil {
		pool.Close()
		return err
	}
	return application.Run(ctx)
}

func New(applicationConfig config.Serve, logger *slog.Logger, dependencies Dependencies) (*Application, error) {
	router, err := httpapi.New(dependencies.DatabaseHealth, applicationConfig.StaticDir, logger, dependencies.ProtectedRoutes, dependencies.PublicRoutes)
	if err != nil {
		return nil, err
	}
	closeDatabase := dependencies.CloseDatabase
	if closeDatabase == nil {
		closeDatabase = func() {}
	}
	return &Application{
		address:             fmt.Sprintf(":%d", applicationConfig.Port),
		closeDatabase:       closeDatabase,
		logger:              logger,
		providerCredentials: dependencies.ProviderCredentials,
		router:              router,
		shutdownTimeout:     applicationConfig.ShutdownTimeout,
		supervisor:          background.NewSupervisor(logger, dependencies.BackgroundLoops...),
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
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	application.router.Server.BaseContext = func(net.Listener) context.Context {
		return runCtx
	}
	application.supervisor.Start(runCtx)
	serverResult := make(chan error, 1)
	go func() {
		application.logger.InfoContext(runCtx, "HTTP server starting", "address", application.address)
		serverResult <- application.router.Start(application.address)
	}()

	select {
	case err := <-serverResult:
		cancelRun()
		shutdownErr := application.shutdown()
		if err != nil && !httpapi.IsServerClosed(err) {
			return errors.Join(fmt.Errorf("serve HTTP: %w", err), shutdownErr)
		}
		return shutdownErr
	case <-ctx.Done():
		cancelRun()
		return application.shutdown()
	}
}

func (application *Application) shutdown() error {
	application.logger.Info("application shutting down")
	application.supervisor.Stop()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), application.shutdownTimeout)
	defer cancel()

	type componentResult struct {
		name string
		err  error
	}
	results := make(chan componentResult, 3)
	go func() {
		results <- componentResult{name: "HTTP server", err: application.router.Shutdown(shutdownCtx)}
	}()
	go func() {
		results <- componentResult{name: "background loops", err: application.supervisor.Wait(shutdownCtx)}
	}()
	go func() {
		application.closeDatabase()
		results <- componentResult{name: "database"}
	}()

	remaining := 3
	var shutdownErrors []error
	for remaining > 0 {
		select {
		case result := <-results:
			remaining--
			if result.err != nil {
				shutdownErrors = append(shutdownErrors, fmt.Errorf("stop %s: %w", result.name, result.err))
			}
		case <-shutdownCtx.Done():
			application.logger.Warn("application exceeded shutdown deadline", "remaining_components", remaining)
			return errors.Join(append(shutdownErrors, shutdownCtx.Err(), application.router.Close())...)
		}
	}
	application.logger.Info("application stopped")
	return errors.Join(shutdownErrors...)
}
