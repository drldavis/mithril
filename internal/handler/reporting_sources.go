package handler

import (
	"github.com/drldavis/mithril/internal/service"
	"github.com/labstack/echo/v4"
	"net/http"
)

type ReportingSources struct{ service *service.ReportingReadService }

func NewReportingSources(s *service.ReportingReadService) *ReportingSources {
	return &ReportingSources{s}
}
func (h *ReportingSources) Get(c echo.Context) error {
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.ErrUnauthorized
	}
	result, err := h.service.Sources(c.Request().Context(), identity.TenantID)
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, result)
}
