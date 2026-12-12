package defuddle

import (
	"errors"
	"fmt"
)

// Sentinel errors for caller-branching logic via errors.Is().
var (
	// ErrNotHTML is returned when the fetched content is not HTML.
	ErrNotHTML = errors.New("defuddle: content is not HTML")

	// ErrNotModified is returned by the URL fetch path when the server responds
	// with HTTP 304 Not Modified (e.g. in response to a caller-supplied
	// If-None-Match / If-Modified-Since header). It is a non-error signal that
	// the resource is unchanged, distinct from a fetch failure.
	ErrNotModified = errors.New("resource not modified")

	// ErrTooLarge is returned when the fetched content exceeds the size limit.
	ErrTooLarge = errors.New("defuddle: content exceeds size limit")

	// ErrTimeout is returned when a fetch operation times out.
	ErrTimeout = errors.New("defuddle: request timed out")

	// ErrHTTPStatus is returned when a fetched URL responds with a non-2xx HTTP status.
	ErrHTTPStatus = errors.New("defuddle: unexpected HTTP status")

	errNilResponse     = errors.New("defuddle: nil HTTP response")
	errNilResponseBody = errors.New("defuddle: nil HTTP response body")
)

// HTTPStatusError reports a non-success HTTP response from ParseFromURL or ParseResponse.
type HTTPStatusError struct {
	URL        string
	Status     string
	StatusCode int
	// RetryAfter is the raw Retry-After header (delay in seconds or HTTP date).
	RetryAfter string
}

func (e *HTTPStatusError) Error() string {
	if e == nil {
		return ErrHTTPStatus.Error()
	}
	if e.URL == "" {
		return fmt.Sprintf("%s: %s", ErrHTTPStatus, e.Status)
	}
	return fmt.Sprintf("%s for %s: %s", ErrHTTPStatus, diagnosticURL(e.URL), e.Status)
}

func (e *HTTPStatusError) Unwrap() error {
	return ErrHTTPStatus
}
