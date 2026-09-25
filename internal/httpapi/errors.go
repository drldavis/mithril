package httpapi

import (
	"errors"
	"net/http"

	"github.com/drldavis/mithril/internal/service"
	"github.com/labstack/echo/v4"
)

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}

func ErrorHandler(err error, c echo.Context) {
	if c.Response().Committed {
		return
	}

	status := http.StatusInternalServerError
	code := "internal"
	message := "An unexpected error occurred."

	var httpError *echo.HTTPError
	if errors.As(err, &httpError) {
		status = httpError.Code
	}
	if status == http.StatusNotFound {
		code = "not_found"
		message = "The requested resource was not found."
	} else if status == http.StatusBadRequest {
		code = "invalid_request"
		message = "The request is invalid."
	} else if status == http.StatusUnauthorized {
		code = "unauthenticated"
		message = "Authentication is required."
	} else if status == http.StatusForbidden {
		code = "forbidden"
		message = "You are not authorized for this tenant."
	} else if status == http.StatusServiceUnavailable {
		code = "service_unavailable"
		message = "The service is temporarily unavailable."
	}

	switch {
	case errors.Is(err, service.ErrConnectionNotReady):
		status, code, message = http.StatusConflict, "connection_not_ready", "The connection requires authorization."
	case errors.Is(err, service.ErrAssetUnavailable):
		status, code, message = http.StatusConflict, "asset_unavailable", "The selected assets are unavailable."
	case errors.Is(err, service.ErrProviderUnavailable):
		status, code, message = http.StatusServiceUnavailable, "provider_unavailable", "The provider is temporarily unavailable."
	case errors.Is(err, service.ErrServiceUnavailable):
		status, code, message = http.StatusServiceUnavailable, "service_unavailable", "The service is temporarily unavailable."
	}

	response := errorBody{Error: errorDetail{
		Code:      code,
		Message:   message,
		RequestID: c.Response().Header().Get(echo.HeaderXRequestID),
	}}
	if writeErr := c.JSON(status, response); writeErr != nil {
		c.Logger().Error(writeErr)
	}
}
