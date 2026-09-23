package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/drldavis/mithril/internal/auth"
	"github.com/drldavis/mithril/internal/service"
	"github.com/labstack/echo/v4"
)

type SessionVerifier interface {
	Verify(context.Context, string) (auth.VerifiedSession, error)
}

type IdentityResolver interface {
	Resolve(context.Context, string, string) (service.RequestIdentity, error)
}

type Authentication struct {
	identityResolver IdentityResolver
	verifier         SessionVerifier
}

func NewAuthentication(verifier SessionVerifier, identityResolver IdentityResolver) *Authentication {
	return &Authentication{verifier: verifier, identityResolver: identityResolver}
}

func (authentication *Authentication) Handle(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		token, ok := bearerToken(c.Request().Header.Get(echo.HeaderAuthorization))
		if !ok {
			return echo.NewHTTPError(http.StatusUnauthorized)
		}

		verifiedSession, err := authentication.verifier.Verify(c.Request().Context(), token)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrInvalidToken):
				return echo.NewHTTPError(http.StatusUnauthorized)
			case errors.Is(err, auth.ErrVerificationUnavailable):
				return echo.NewHTTPError(http.StatusServiceUnavailable)
			default:
				return echo.NewHTTPError(http.StatusInternalServerError)
			}
		}

		identity, err := authentication.identityResolver.Resolve(
			c.Request().Context(),
			verifiedSession.ClerkUserID,
			verifiedSession.ClerkOrgID,
		)
		if err != nil {
			switch {
			case errors.Is(err, service.ErrForbidden):
				return echo.NewHTTPError(http.StatusForbidden)
			case errors.Is(err, service.ErrServiceUnavailable):
				return echo.NewHTTPError(http.StatusServiceUnavailable)
			default:
				return echo.NewHTTPError(http.StatusInternalServerError)
			}
		}

		request := c.Request().WithContext(service.ContextWithRequestIdentity(c.Request().Context(), identity))
		c.SetRequest(request)
		return next(c)
	}
}

func bearerToken(authorization string) (string, bool) {
	if !strings.HasPrefix(authorization, "Bearer ") {
		return "", false
	}
	token := strings.TrimPrefix(authorization, "Bearer ")
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", false
	}
	return token, true
}
