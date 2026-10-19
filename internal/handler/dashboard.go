package handler

import (
	"github.com/drldavis/mithril/internal/service"
	"github.com/labstack/echo/v4"
	"net/http"
)

type Dashboard struct{ service *service.ReportingReadService }

func NewDashboard(s *service.ReportingReadService) *Dashboard { return &Dashboard{s} }
func (h *Dashboard) Get(c echo.Context) error {
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.ErrUnauthorized
	}
	result, err := h.service.Report(c.Request().Context(), identity.TenantID, service.LeadReportQuery{StartDate: c.QueryParam("start_date"), EndDate: c.QueryParam("end_date")})
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, result)
}
