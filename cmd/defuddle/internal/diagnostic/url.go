// Package diagnostic provides safe URL labels and error presentation.
package diagnostic

import "net/url"

// URL removes credentials, query and fragment from diagnostics.
func URL(raw string) string {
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

type hidden struct{ cause error }

func (e hidden) Error() string { return "request failed" }
func (e hidden) Unwrap() error { return e.cause }

// Error preserves error inspection without disclosing nested transport messages.
func Error(err error) error {
	if err == nil {
		return nil
	}
	return hidden{err}
}
