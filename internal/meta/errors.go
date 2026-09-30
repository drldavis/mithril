package meta

import "errors"

var (
	ErrUnavailable   = errors.New("Meta is temporarily unavailable")
	ErrAuthorization = errors.New("Meta authorization is no longer usable")
	ErrPermission    = errors.New("Meta asset permission is unavailable")
)

func graphError(status, code, subcode int, transient, appAuthenticated bool) error {
	if transient || status == 429 || status >= 500 {
		return ErrUnavailable
	}
	if !appAuthenticated && (code == 10 || (code >= 200 && code <= 299) || subcode == 1690164) {
		return ErrPermission
	}
	switch code {
	case 4, 17, 32, 613, 80004:
		return ErrUnavailable
	case 102, 190:
		if !appAuthenticated {
			return ErrAuthorization
		}
	}
	return ErrUnavailable
}
