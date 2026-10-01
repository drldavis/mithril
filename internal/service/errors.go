package service

import "errors"

var (
	ErrConnectionNotReady  = errors.New("connection is not ready")
	ErrAssetUnavailable    = errors.New("selected asset is unavailable")
	ErrProviderUnavailable = errors.New("provider is unavailable")
	ErrForbidden           = errors.New("identity is forbidden")
	ErrServiceUnavailable  = errors.New("service dependency is unavailable")
)
