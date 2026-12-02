package defuddle

import (
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"golang.org/x/net/idna"
)

var errRedirectLimit = errors.New("stopped after 10 redirects")

// originScopedClient preserves caller policy without changing a shared client.
// Option header names remain protected even if a callback changes their values
// or rewrites the redirect destination.
func originScopedClient(client *http.Client, origin *url.URL, headers http.Header) *http.Client {
	if len(headers) == 0 {
		return client
	}
	copied := *client
	// A callback may mutate via[0].URL; retain the submitted origin independently.
	original := *origin
	origin = &original
	policy := client.CheckRedirect
	copied.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !sameHTTPOrigin(origin, req.URL) {
			removeOptionHeaders(req.Header, headers)
		} else if !sameHTTPOrigin(origin, via[len(via)-1].URL) {
			// Go can suppress credentials on every hop following a foreign
			// redirect. Restore them only on return to their original origin.
			// Leave cookies managed by a jar to net/http's update semantics.
			for key := range headers {
				name := http.CanonicalHeaderKey(key)
				if name == "Cookie" && client.Jar != nil {
					continue
				}
				if _, present := req.Header[name]; !present {
					req.Header[name] = append([]string(nil), via[0].Header.Values(name)...)
				}
			}
		}
		if policy != nil {
			if err := policy(req, via); err != nil {
				return err
			}
		} else if len(via) >= 10 {
			return errRedirectLimit
		}
		if !sameHTTPOrigin(origin, req.URL) {
			removeOptionHeaders(req.Header, headers)
		}
		return nil
	}
	return &copied
}

func removeOptionHeaders(header, options http.Header) {
	for key := range header {
		for protected := range options {
			if strings.EqualFold(key, protected) {
				delete(header, key)
				break
			}
		}
	}
}

func sameHTTPOrigin(a, b *url.URL) bool {
	if a == nil || b == nil || !strings.EqualFold(a.Scheme, b.Scheme) || !sameHTTPHost(a.Hostname(), b.Hostname()) {
		return false
	}
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		if strings.EqualFold(u.Scheme, "https") {
			return "443"
		}
		return "80"
	}
	return port(a) == port(b)
}

// DNS compares wire names. Unicode case folding can conflate distinct IDNs,
// and IPv6 scope identifiers are case-sensitive.
func sameHTTPHost(a, b string) bool {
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
