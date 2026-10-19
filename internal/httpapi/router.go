package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/drldavis/mithril/internal/handler"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

var fingerprintedAsset = regexp.MustCompile(`[-.][A-Za-z0-9_-]{8,}\.[A-Za-z0-9]+$`)

type ProtectedRoutes struct {
	Authentication   echo.MiddlewareFunc
	Me               *handler.Me
	Square           *handler.Square
	Meta             *handler.MetaConnection
	Connections      *handler.Connections
	ReportImports    *handler.ReportImports
	ReportingSources *handler.ReportingSources
	Dashboard        *handler.Dashboard
}

type PublicRoutes struct {
	Square   *handler.Square
	Waitlist *handler.Waitlist
}

func New(databaseHealth handler.DatabaseHealth, staticDir string, logger *slog.Logger, protected *ProtectedRoutes, public ...PublicRoutes) (*echo.Echo, error) {
	staticHandler, err := newStaticHandler(staticDir)
	if err != nil {
		return nil, err
	}

	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	e.HTTPErrorHandler = ErrorHandler
	e.Use(middleware.RequestID())
	e.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		LogMethod:    true,
		LogRoutePath: true,
		LogStatus:    true,
		LogLatency:   true,
		LogRequestID: true,
		LogError:     true,
		HandleError:  true,
		LogValuesFunc: func(c echo.Context, values middleware.RequestLoggerValues) error {
			logger.InfoContext(c.Request().Context(), "HTTP request",
				"method", values.Method,
				"route", values.RoutePath,
				"status", values.Status,
				"latency", values.Latency,
				"request_id", values.RequestID,
				"has_error", values.Error != nil,
			)
			return nil
		},
	}))
	e.Use(middleware.Recover())

	health := handler.NewHealth(databaseHealth)
	e.GET("/health", health.Get)
	e.GET("/privacy", handler.Privacy)
	e.HEAD("/privacy", handler.Privacy)
	if protected != nil {
		e.GET("/api/v1/me", protected.Me.Get, protected.Authentication)
		if protected.Meta != nil {
			e.POST("/api/v1/connections/meta/authorize", protected.Meta.Authorize, protected.Authentication)
			e.GET("/oauth/meta/callback", protected.Meta.Callback)
			e.GET("/api/v1/connections/meta/assets", protected.Meta.Assets, protected.Authentication)
			e.PUT("/api/v1/connections/meta/selection", protected.Meta.Select, protected.Authentication)
		}

		if protected.ReportImports != nil {
			e.POST("/api/v1/reporting/imports/preview", protected.ReportImports.Preview, protected.Authentication)
			e.POST("/api/v1/reporting/imports", protected.ReportImports.Accept, protected.Authentication)
			e.GET("/api/v1/reporting/imports/:import_id", protected.ReportImports.Get, protected.Authentication)
		}
		if protected.ReportingSources != nil {
			e.GET("/api/v1/reporting/sources", protected.ReportingSources.Get, protected.Authentication)
		}
		if protected.Dashboard != nil {
			e.GET("/api/v1/dashboard", protected.Dashboard.Get, protected.Authentication)
		}
		if protected.Square != nil {
			e.POST("/api/v1/connections/square/authorize", protected.Square.Authorize, protected.Authentication)
		}
		if protected.Connections != nil {
			e.GET("/api/v1/connections", protected.Connections.Get, protected.Authentication)
		}
	}
	for _, routes := range public {
		if routes.Waitlist != nil {
			e.POST("/api/v1/waitlist", routes.Waitlist.Post)
		}
		if routes.Square != nil {
			e.GET("/oauth/square/callback", routes.Square.Callback)
		}
	}
	e.Any("/api", func(c echo.Context) error { return echo.ErrNotFound })
	e.Any("/api/*", func(c echo.Context) error { return echo.ErrNotFound })
	e.GET("/*", staticHandler)
	e.HEAD("/*", staticHandler)
	return e, nil
}

func newStaticHandler(staticDir string) (echo.HandlerFunc, error) {
	root, err := filepath.Abs(staticDir)
	if err != nil {
		return nil, fmt.Errorf("resolve static directory: %w", err)
	}
	indexPath := filepath.Join(root, "index.html")
	if info, err := os.Stat(indexPath); err != nil || info.IsDir() {
		return nil, fmt.Errorf("frontend index is unavailable in %s", staticDir)
	}

	return func(c echo.Context) error {
		requestPath := strings.TrimPrefix(filepath.Clean(c.Request().URL.Path), string(filepath.Separator))
		candidate := filepath.Join(root, requestPath)
		relative, err := filepath.Rel(root, candidate)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return echo.ErrNotFound
		}

		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			if candidate == indexPath {
				c.Response().Header().Set("Cache-Control", "no-cache")
			} else if fingerprintedAsset.MatchString(info.Name()) {
				c.Response().Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			return c.File(candidate)
		}

		c.Response().Header().Set("Cache-Control", "no-cache")
		return c.File(indexPath)
	}, nil
}

func IsServerClosed(err error) bool {
	return err == http.ErrServerClosed || strings.Contains(err.Error(), "Server closed")
}
