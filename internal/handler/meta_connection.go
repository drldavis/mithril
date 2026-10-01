package handler

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"

	"github.com/drldavis/mithril/internal/meta"
	"github.com/drldavis/mithril/internal/service"
	"github.com/labstack/echo/v4"
)

type MetaConnection struct {
	service      *service.MetaConnectionService
	secureCookie bool
}

func NewMetaConnection(connectionService *service.MetaConnectionService, secureCookie bool) *MetaConnection {
	return &MetaConnection{service: connectionService, secureCookie: secureCookie}
}

func (h *MetaConnection) Authorize(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	var body struct {
		Purpose string `json:"purpose"`
	}
	if err := decodeConnectionRequest(c, &body); err != nil {
		return err
	}
	if body.Purpose != "" && body.Purpose != "setup" {
		return echo.ErrBadRequest
	}
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.ErrInternalServerError
	}
	authorization, err := h.service.Authorize(c.Request().Context(), identity.TenantID, body.Purpose)
	if err != nil {
		return err
	}
	c.SetCookie(&http.Cookie{Name: metaCookieName(authorization.State), Value: authorization.Binding,
		Path: "/oauth/meta/callback", HttpOnly: true, Secure: h.secureCookie,
		SameSite: http.SameSiteLaxMode, MaxAge: int(service.MetaAttemptLifetime.Seconds()), Expires: authorization.ExpiresAt})
	return c.JSON(http.StatusOK, map[string]string{"authorization_url": authorization.URL})
}

func (h *MetaConnection) Callback(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	c.Response().Header().Set("Referrer-Policy", "no-referrer")
	target := "/connections?provider=meta&result=failed&code=authorization_failed"
	query, err := url.ParseQuery(c.Request().URL.RawQuery)
	if err != nil || len(query["state"]) != 1 || len(query["code"]) > 1 || len(query["error"]) > 1 ||
		(len(query["code"]) > 0 && len(query["error"]) > 0) {
		return c.Redirect(http.StatusSeeOther, target)
	}
	state := query.Get("state")
	var cookie *http.Cookie
	for _, candidate := range c.Request().Cookies() {
		if candidate.Name == metaCookieName(state) {
			if cookie != nil {
				return c.Redirect(http.StatusSeeOther, target)
			}
			cookie = candidate
		}
	}
	if cookie == nil {
		return c.Redirect(http.StatusSeeOther, target)
	}
	claimed, err := h.service.Complete(c.Request().Context(), state, cookie.Value, query.Get("code"), len(query["error"]) != 0)
	if claimed {
		c.SetCookie(&http.Cookie{Name: cookie.Name, Path: "/oauth/meta/callback", HttpOnly: true,
			Secure: h.secureCookie, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	}
	if err == nil {
		target = "/connections?provider=meta&result=authorized"
	}
	return c.Redirect(http.StatusSeeOther, target)
}

func (h *MetaConnection) Assets(c echo.Context) error {
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.ErrInternalServerError
	}
	assets, err := h.service.Assets(c.Request().Context(), identity.TenantID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, assets)
}

func (h *MetaConnection) Select(c echo.Context) error {
	var body struct {
		AdAccountID string `json:"ad_account_id"`
	}
	if err := decodeConnectionRequest(c, &body); err != nil {
		return err
	}
	if !meta.ValidAccountID(body.AdAccountID) {
		return echo.ErrBadRequest
	}
	identity, ok := service.RequestIdentityFromContext(c.Request().Context())
	if !ok {
		return echo.ErrInternalServerError
	}
	selected, err := h.service.Select(c.Request().Context(), identity.TenantID, body.AdAccountID)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, selected)
}

func metaCookieName(state string) string {
	hash := sha256.Sum256([]byte(state))
	return "meta_oauth_" + hex.EncodeToString(hash[:])
}

func decodeConnectionRequest(c echo.Context, destination any) error {
	body, err := io.ReadAll(http.MaxBytesReader(c.Response(), c.Request().Body, 4096))
	body = bytes.TrimSpace(body)
	if err != nil || len(body) == 0 || body[0] != '{' {
		return echo.ErrBadRequest
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(destination); err != nil {
		return echo.ErrBadRequest
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		return echo.ErrBadRequest
	}
	return nil
}
