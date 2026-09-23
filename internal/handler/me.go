package handler

import (
	"net/http"

	"github.com/drldavis/mithril/internal/service"
	"github.com/labstack/echo/v4"
)

type Me struct{}

type meResponse struct {
	User   userResponse   `json:"user"`
	Tenant tenantResponse `json:"tenant"`
}

type userResponse struct {
	ID string `json:"id"`
}

type tenantResponse struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func NewMe() *Me {
	return &Me{}
}

func (handler *Me) Get(c echo.Context) error {
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.NewHTTPError(http.StatusInternalServerError)
	}
	return c.JSON(http.StatusOK, meResponse{
		User: userResponse{ID: identity.UserID.String()},
		Tenant: tenantResponse{
			ID:   identity.TenantID.String(),
			Name: identity.TenantName,
		},
	})
}
