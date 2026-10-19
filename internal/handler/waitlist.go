package handler

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"strings"

	"github.com/drldavis/mithril/internal/store"
	"github.com/labstack/echo/v4"
)

type Waitlist struct{ queries *store.Queries }

func NewWaitlist(queries *store.Queries) *Waitlist {
	return &Waitlist{queries: queries}
}

func (h *Waitlist) Post(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	mediaType, _, err := mime.ParseMediaType(c.Request().Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return echo.NewHTTPError(http.StatusBadRequest)
	}
	var input struct {
		Email string `json:"email"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Response(), c.Request().Body, 1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return echo.NewHTTPError(http.StatusBadRequest)
	}
	email := strings.ToLower(strings.TrimSpace(input.Email))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 254 || strings.ContainsAny(email, "\r\n") {
		return echo.NewHTTPError(http.StatusBadRequest)
	}
	if err := h.queries.CreateWaitlistSignup(c.Request().Context(), email); err != nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable)
	}
	return c.NoContent(http.StatusNoContent)
}
