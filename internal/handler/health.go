package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
)

const healthTimeout = 2 * time.Second

type DatabaseHealth interface {
	Ping(context.Context) error
}

type Health struct {
	database DatabaseHealth
}

func NewHealth(database DatabaseHealth) *Health {
	return &Health{database: database}
}

func (health *Health) Get(c echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), healthTimeout)
	defer cancel()
	if err := health.database.Ping(ctx); err != nil {
		return c.JSON(http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
	}
	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}
