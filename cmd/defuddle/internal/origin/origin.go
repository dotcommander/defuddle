// Package origin compares the HTTP origins used for caller-supplied headers.
package origin

import (
	"net/netip"
	"net/url"
	"strings"

	"golang.org/x/net/idna"
)

// Same compares scheme, hostname and effective port. Only HTTP(S) origins qualify.
func Same(a, b *url.URL) bool {
	if a == nil || b == nil || a.Hostname() == "" ||
		!strings.EqualFold(a.Scheme, b.Scheme) || !sameHost(a.Hostname(), b.Hostname()) {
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

// DNS compares wire names. Unicode case folding can conflate distinct IDNs,
// and IPv6 scope identifiers are case-sensitive.
func sameHost(a, b string) bool {
	if ip, err := netip.ParseAddr(a); err == nil {
		other, err := netip.ParseAddr(b)
		return err == nil && ip == other
	}
	left, err := idna.Lookup.ToASCII(a)
	if err != nil || left == "" {
		return false
	}
	right, err := idna.Lookup.ToASCII(b)
	return err == nil && strings.EqualFold(left, right)
}

func portOrDefault(u *url.URL, fallback string) string {
	if port := u.Port(); port != "" {
		return port
	}
	return fallback
}
