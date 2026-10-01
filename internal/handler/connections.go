package handler

import (
	"net/http"

	"github.com/drldavis/mithril/internal/service"
	"github.com/labstack/echo/v4"
)

type Connections struct{ service *service.ConnectionsService }

func NewConnections(connections *service.ConnectionsService) *Connections {
	return &Connections{service: connections}
}

func (h *Connections) Get(c echo.Context) error {
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized)
	}
	result, err := h.service.Get(c.Request().Context(), identity.TenantID)
	if err != nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, result)
}
