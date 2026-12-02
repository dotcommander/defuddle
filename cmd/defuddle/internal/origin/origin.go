// Package origin compares the HTTP origins used for caller-supplied headers.
package origin

import (
	"net/url"
	"strings"
)

// Same compares scheme, hostname and effective port. Only HTTP(S) origins qualify.
func Same(a, b *url.URL) bool {
	if a == nil || b == nil || a.Hostname() == "" ||
		!strings.EqualFold(a.Scheme, b.Scheme) || !strings.EqualFold(a.Hostname(), b.Hostname()) {
		return false
	}
	defaultPort := ""
	switch strings.ToLower(a.Scheme) {
	case "http":
		defaultPort = "80"
	case "https":
		defaultPort = "443"
	default:
		return false
	}
	return portOrDefault(a, defaultPort) == portOrDefault(b, defaultPort)
}

func portOrDefault(u *url.URL, fallback string) string {
	if port := u.Port(); port != "" {
		return port
	}
	return fallback
}
