package defuddle

import (
	"errors"
	"net/url"
)

// diagnosticURL excludes URL userinfo, query and fragment from error messages.
func diagnosticURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "[invalid URL]"
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.String()
}

type fetchDiagnosticError struct {
	cause   error
	message string
}

func (e fetchDiagnosticError) Error() string { return e.message }
func (e fetchDiagnosticError) Unwrap() error { return e.cause }

func safeFetchError(err error) error {
	if err == nil {
		return nil
	}
	var urlErr *url.Error
	if errors.Is(err, errRedirectLimit) || (errors.As(err, &urlErr) && urlErr.Err != nil && urlErr.Err.Error() == errRedirectLimit.Error()) {
		return fetchDiagnosticError{cause: err, message: errRedirectLimit.Error()}
	}
	if errors.Is(err, errInvalidRequestURL) {
		return fetchDiagnosticError{cause: err, message: errInvalidRequestURL.Error()}
	}
	return fetchDiagnosticError{cause: err, message: "request failed"}
}
