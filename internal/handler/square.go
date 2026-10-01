package handler

import (
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"

	"github.com/drldavis/mithril/internal/service"
	"github.com/labstack/echo/v4"
)

type Square struct{ service *service.SquareService }

func NewSquare(square *service.SquareService) *Square { return &Square{service: square} }

func (h *Square) Authorize(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	c.Response().Header().Set("Referrer-Policy", "no-referrer")
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.NewHTTPError(http.StatusUnauthorized)
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Response(), c.Request().Body, 1024))
	var body map[string]json.RawMessage
	if err := decoder.Decode(&body); err != nil || body == nil || len(body) != 0 {
		return echo.NewHTTPError(http.StatusBadRequest)
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return echo.NewHTTPError(http.StatusBadRequest)
	}
	authorization, err := h.service.BeginAuthorization(c.Request().Context(), identity.TenantID)
	if err != nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable)
	}
	cookie := oauthCookie(authorization.Secure, authorization.State, 900)
	c.SetCookie(cookie)
	return c.JSON(http.StatusOK, struct {
		URL string `json:"authorization_url"`
	}{URL: authorization.URL})
}

func oauthCookie(secure bool, value string, maxAge int) *http.Cookie {
	name := "square_oauth_state"
	if secure {
		name = "__Host-square_oauth_state"
	}
	return &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode}
}

func (h *Square) Callback(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	c.Response().Header().Set("Referrer-Policy", "no-referrer")
	destination := "/connections?provider=square&result=failed&code=authorization_failed"
	if len(c.Request().URL.RawQuery) > 8192 {
		return c.Redirect(http.StatusFound, destination)
	}
	query, err := url.ParseQuery(c.Request().URL.RawQuery)
	if err != nil {
		return c.Redirect(http.StatusFound, destination)
	}
	state := query.Get("state")
	nonce, err := base64.RawURLEncoding.DecodeString(state)
	if err != nil || len(nonce) != 32 || len(query["state"]) != 1 {
		return c.Redirect(http.StatusFound, destination)
	}
	cookieTemplate := oauthCookie(h.service.SecureCookie(), "", -1)
	cookie, err := c.Cookie(cookieTemplate.Name)
	if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		return c.Redirect(http.StatusFound, destination)
	}
	c.SetCookie(cookieTemplate)
	code, providerError := query.Get("code"), query.Get("error")
	valid := len(query["code"]) <= 1 && len(query["error"]) <= 1 && (code != "") != (providerError != "") && len(code) <= 4096 && len(providerError) <= 256
	// A bound malformed callback consumes its attempt as a failure as well.
	if !valid {
		code = ""
		providerError = "invalid_callback"
	}
	if err := h.service.CompleteAuthorization(c.Request().Context(), state, code, providerError != ""); err == nil {
		destination = "/connections?provider=square&result=connected"
	}
	return c.Redirect(http.StatusFound, destination)
}
