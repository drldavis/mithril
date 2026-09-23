package service

import "errors"

var (
	ErrForbidden          = errors.New("identity is forbidden")
	ErrServiceUnavailable = errors.New("identity dependency is unavailable")
)
