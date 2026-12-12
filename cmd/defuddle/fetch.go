// Package main: single-shot HTML fetch for ordinary and automatic rendering paths.
//
// fetchHTML performs one plain GET and returns decoded HTML with its final URL so
// the shell detector can classify the page before deciding whether to escalate
// to a browser render. It deliberately mirrors the library's internal fetch
// hardening (size cap via readCapped, HTTP-status / content-type / timeout
// typing via the exported defuddle sentinels) so the exit-code contract holds
// on the auto path. It cannot call the library's own fetch (unexported) and the
// CLI must not add exported library symbols (would break the standalone CLI
// build until a library release — see CLAUDE.md false-green caveat), hence this
// small self-contained mirror.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"

	"github.com/dotcommander/defuddle"
	"github.com/dotcommander/defuddle/cmd/defuddle/internal/diagnostic"
	"golang.org/x/net/html/charset"
)

type fetchedDocument struct {
	HTML string
	URL  string
}

// fetchHTML GETs rawURL and returns the response body. client carries the CLI's
// --user-agent/--header/--proxy/--timeout overrides (may be nil, in which case
// an unbounded http.Client is used and ctx alone bounds the fetch).
func fetchHTML(ctx context.Context, rawURL string, client *http.Client, headers http.Header) (fetchedDocument, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fetchedDocument{}, fmt.Errorf("%w: fetch %s: %w", ErrCLIUsage, diagnostic.URL(rawURL), diagnostic.Error(err))
	}

	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", fmt.Sprintf("Mozilla/5.0 (compatible; Defuddle/%s; +https://github.com/dotcommander/defuddle)", defuddle.Version))
	}
	httpClient := client
	if httpClient == nil {
		httpClient = &http.Client{}
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return fetchedDocument{}, fetchContextError(rawURL, ctx.Err())
		}
		if isTimeoutError(err) {
			return fetchedDocument{}, fmt.Errorf("fetch %s: %w", diagnostic.URL(rawURL), errors.Join(defuddle.ErrTimeout, diagnostic.Error(err)))
		}
		return fetchedDocument{}, fmt.Errorf("fetch %s: %w", diagnostic.URL(rawURL), diagnostic.Error(err))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotModified {
		return fetchedDocument{}, defuddle.ErrNotModified
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fetchedDocument{}, fmt.Errorf("fetch %s: %s: %w", diagnostic.URL(rawURL), resp.Status, defuddle.ErrHTTPStatus)
	}

	ct := resp.Header.Get("Content-Type")
	if !isDocumentContentType(ct) {
		return fetchedDocument{}, fmt.Errorf("fetch %s: content-type %q: %w", diagnostic.URL(rawURL), ct, defuddle.ErrNotHTML)
	}

	body, err := readCapped(resp.Body, diagnostic.URL(rawURL))
	if err != nil {
		if ctx.Err() != nil {
			return fetchedDocument{}, fetchContextError(rawURL, ctx.Err())
		}
		if isTimeoutError(err) {
			return fetchedDocument{}, fmt.Errorf("fetch %s: %w", diagnostic.URL(rawURL), errors.Join(defuddle.ErrTimeout, diagnostic.Error(err)))
		}
		return fetchedDocument{}, diagnostic.Error(err)
	}
	html := string(body)
	reader, decodeErr := charset.NewReader(bytes.NewReader(body), ct)
	if decodeErr == nil {
		decoded, err := io.ReadAll(reader)
		if err != nil {
			return fetchedDocument{}, fmt.Errorf("decoding %s: %w", diagnostic.URL(rawURL), diagnostic.Error(err))
		}
		html = string(decoded)
	}
	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
		if strings.EqualFold(resp.Request.URL.Hostname(), "pkg.go.dev") && resp.Request.URL.Fragment == "" {
			finalURL = pkgsiteDocumentURL(resp.Request)
		}
	}
	return fetchedDocument{HTML: html, URL: finalURL}, nil
}

func isDocumentContentType(contentType string) bool {
	if contentType == "" {
		return true
	}
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	return strings.HasPrefix(mediaType, "text/") ||
		mediaType == "application/xml" ||
		strings.HasSuffix(mediaType, "+xml")
}

func fetchContextError(rawURL string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		err = errors.Join(defuddle.ErrTimeout, err)
	}
	return fmt.Errorf("fetch %s: %w", diagnostic.URL(rawURL), err)
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// pkgsiteDocumentURL recovers the symbol anchor when net/http follows a
// canonical redirect. An explicit replacement (including an empty "#") wins.
func pkgsiteDocumentURL(req *http.Request) string {
	final := *req.URL
	for hop := req; hop != nil && hop.URL != nil; {
		if hop.URL.Fragment != "" {
			final.Fragment, final.RawFragment = hop.URL.Fragment, hop.URL.RawFragment
			break
		}
		if hop.Response == nil || strings.Contains(hop.Response.Header.Get("Location"), "#") {
			break
		}
		hop = hop.Response.Request
	}
	return final.String()
}
