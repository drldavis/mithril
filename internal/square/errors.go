package square

import "errors"

var (
	ErrUnavailable     = errors.New("square unavailable")
	ErrInvalidResponse = errors.New("square response invalid")
	ErrAccessToken     = errors.New("square access token rejected")
	ErrGrant           = errors.New("square authorization rejected")
	ErrPermission      = errors.New("square permission missing")
	ErrNotFound        = errors.New("square resource unavailable")
)
