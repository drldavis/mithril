package handler

import (
	"net/http"

	"github.com/drldavis/mithril/internal/service"
	"github.com/labstack/echo/v4"
)

type Connections struct{ service *service.ConnectionService }

func NewConnections(connectionService *service.ConnectionService) *Connections {
	return &Connections{service: connectionService}
}

func (h *Connections) Get(c echo.Context) error {
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.ErrInternalServerError
	}
	result, err := h.service.Get(c.Request().Context(), identity.TenantID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, result)
}
