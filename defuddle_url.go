package defuddle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxResponseSize is the maximum HTML body size (5 MB).
const maxResponseSize = 5 * 1024 * 1024

// ParseFromURL fetches content from a URL and parses it.
// This corresponds to Node.js usage: Defuddle(htmlOrDom, url?, options?)
func ParseFromURL(ctx context.Context, rawURL string, options *Options) (*Result, error) {
	if options == nil {
		options = &Options{}
	}
	client := options.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := fetchResponse(ctx, client, options.Headers, rawURL)
	if err != nil {
		return nil, responseError(ctx, rawURL, fmt.Errorf("fetch %s: %w", diagnosticURL(rawURL), safeFetchError(err)))
	}
	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil {
			slog.Warn("Failed to close response", "error", closeErr)
		}
	}()
	return parseResponse(ctx, resp, options, rawURL)
}

func responseError(ctx context.Context, rawURL string, err error) error {
	if cause := ctx.Err(); cause != nil {
		if errors.Is(cause, context.DeadlineExceeded) {
			cause = errors.Join(ErrTimeout, cause)
		}
		return fmt.Errorf("fetch %s: %w", diagnosticURL(rawURL), cause)
	}
	if isTimeoutError(err) {
		return fmt.Errorf("%w: %w", ErrTimeout, err)
	}
	return err
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func fetchResponse(ctx context.Context, client *http.Client, headers http.Header, rawURL string) (*http.Response, error) {
	reqURL, err := validateRequestURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch URL %s: %w", rawURL, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch URL %s: %w", rawURL, err)
	}
	headers = headers.Clone()
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", fmt.Sprintf("Mozilla/5.0 (compatible; Defuddle/%s; +https://github.com/dotcommander/defuddle)", Version))
	}

	client = originScopedClient(client, req.URL, headers)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch URL %s: %w", rawURL, err)
	}
	return resp, nil
}

// ParseResponse extracts a document from resp without making another request.
// It reads from the current position in resp.Body. The caller closes the body.
// Use ctx on the originating request as well to interrupt blocked network reads.
// Options.URL overrides the final request URL for extraction and link resolution.
func ParseResponse(ctx context.Context, resp *http.Response, options *Options) (*Result, error) {
	return parseResponse(ctx, resp, options, "")
}

func parseResponse(ctx context.Context, resp *http.Response, options *Options, responseURL string) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, responseError(ctx, responseURL, err)
	}
	if resp == nil {
		return nil, errNilResponse
	}
	if resp.Request != nil && resp.Request.URL != nil {
		responseURL = resp.Request.URL.String()
		if strings.EqualFold(resp.Request.URL.Hostname(), "pkg.go.dev") && resp.Request.URL.Fragment == "" {
			responseURL = pkgsiteDocumentURL(resp.Request)
		}
	}
	if resp.StatusCode == http.StatusNotModified {
		return nil, ErrNotModified
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, &HTTPStatusError{URL: responseURL, Status: resp.Status, StatusCode: resp.StatusCode, RetryAfter: resp.Header.Get("Retry-After")}
	}
	ct := resp.Header.Get("Content-Type")
	if !isDocumentContentType(ct) {
		return nil, fmt.Errorf("fetch %s: content-type %q: %w", diagnosticURL(responseURL), ct, ErrNotHTML)
	}
	if resp.ContentLength > maxResponseSize {
		return nil, fmt.Errorf("fetch %s: response %d bytes: %w", diagnosticURL(responseURL), resp.ContentLength, ErrTooLarge)
	}
	if resp.Body == nil {
		return nil, errNilResponseBody
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize+1))
	if err != nil {
		return nil, responseError(ctx, responseURL, fmt.Errorf("fetch %s: read response: %w", diagnosticURL(responseURL), safeFetchError(err)))
	}
	if err := ctx.Err(); err != nil {
		return nil, responseError(ctx, responseURL, err)
	}
	if len(body) > maxResponseSize {
		return nil, fmt.Errorf("fetch %s: response exceeds %d bytes: %w", diagnosticURL(responseURL), maxResponseSize, ErrTooLarge)
	}
	html, err := toUTF8(body, ct)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: charset conversion: %w", diagnosticURL(responseURL), safeFetchError(err))
	}
	var opts Options
	if options != nil {
		opts = *options
	}
	if opts.URL == "" {
		opts.URL = responseURL
	}
	result, err := ParseFromString(ctx, html, &opts)
	if err != nil {
		return nil, err
	}
	result.HTTP = &HTTPMetadata{URL: responseURL, StatusCode: resp.StatusCode, ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified")}
	return result, nil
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

func validateRequestURL(rawURL string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errInvalidRequestURL, err)
	}
	if !parsed.IsAbs() ||
		(!strings.EqualFold(parsed.Scheme, "http") && !strings.EqualFold(parsed.Scheme, "https")) ||
		parsed.Host == "" {
		return "", errInvalidRequestURL
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	return parsed.String(), nil
}

// ParseFromString parses HTML content directly from a string
// This is useful when you already have the HTML content (e.g., from browser automation)
func ParseFromString(ctx context.Context, html string, options *Options) (*Result, error) {
	if options == nil {
		options = &Options{}
	}

	// Create Defuddle instance and parse
	defuddle, err := NewDefuddle(html, options)
	if err != nil {
		return nil, fmt.Errorf("failed to create Defuddle instance: %w", err)
	}

	return defuddle.Parse(ctx)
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
