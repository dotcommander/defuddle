// Package main: HTTP client construction for the parse command.
//
// buildHTTPClient assembles standard-library HTTP settings from CLI fetch flags
// (--user-agent, --header, --proxy, --timeout). It returns nil when all
// flags are unset so callers can fall through to defuddle's built-in
// default client (preserves prior behavior).
package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/dotcommander/defuddle/cmd/defuddle/internal/origin"
)

var errFetchRedirectLimit = errors.New("stopped after 10 redirects")

type fetchClient struct {
	client  *http.Client
	headers http.Header
}

// buildHTTPClient returns standard-library client settings from CLI fetch flags,
// or nil if no fetch flag overrides are present (so the defuddle library uses
// its hardened default client).
//
// timeout has a non-zero default (30s) from the CLI flag definition; it is
// always applied to the constructed client when other flags trigger creation,
// but does not itself force creation when no other flag is set (defuddle's
// default client already uses 30s and the request context carries the
// timeout for cancellation).
func buildHTTPClient(userAgent string, headers []string, proxy string, timeout time.Duration) (*fetchClient, error) {
	// Validate headers up front; surface parse errors before constructing the client.
	parsed := make([][2]string, 0, len(headers))
	for _, h := range headers {
		k, v, err := parseHeader(h)
		if err != nil {
			return nil, err
		}
		parsed = append(parsed, [2]string{k, v})
	}

	// If no fetch-shaping flags are set, return nil and let defuddle use its default client.
	if userAgent == "" && len(parsed) == 0 && proxy == "" {
		return nil, nil
	}

	requestHeaders := make(http.Header)
	if userAgent != "" {
		requestHeaders.Set("User-Agent", userAgent)
	}
	for _, kv := range parsed {
		requestHeaders.Add(kv[0], kv[1])
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxy != "" {
		proxyURL, err := url.Parse(proxy)
		if err != nil {
			return nil, fmt.Errorf("%w: malformed --proxy URL", ErrCLIUsage)
		}
		switch proxyURL.Scheme {
		case "http", "https", "socks5":
		default:
			return nil, fmt.Errorf("%w (accepted schemes: http, https, socks5)", ErrInvalidProxyScheme)
		}
		if proxyURL.Hostname() == "" {
			return nil, fmt.Errorf("%w: --proxy requires a hostname", ErrCLIUsage)
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	client := &http.Client{Transport: transport, Timeout: timeout}
	if len(requestHeaders) > 0 {
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errFetchRedirectLimit
			}
			if !origin.Same(via[0].URL, req.URL) {
				for key := range requestHeaders {
					req.Header.Del(key)
				}
			}
			return nil
		}
	}
	return &fetchClient{
		client:  client,
		headers: requestHeaders,
	}, nil
}
