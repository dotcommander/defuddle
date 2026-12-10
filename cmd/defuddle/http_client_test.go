package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dotcommander/defuddle"
)

func TestParseHeader(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		in        string
		wantKey   string
		wantVal   string
		wantError bool
	}{
		{"simple", "X-Foo: bar", "X-Foo", "bar", false},
		{"trims whitespace", "  Authorization  :   Bearer abc  ", "Authorization", "Bearer abc", false},
		{"value with colon", "X-Url: https://example.com/p", "X-Url", "https://example.com/p", false},
		{"empty value allowed", "X-Empty:", "X-Empty", "", false},
		{"missing colon", "no-colon-here", "", "", true},
		{"empty header name", ": value", "", "", true},
		{"blank header name", "   : value", "", "", true},
		{"empty string", "", "", "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			k, v, err := parseHeader(tc.in)
			if tc.wantError {
				if err == nil {
					t.Fatalf("parseHeader(%q) expected error, got nil", tc.in)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseHeader(%q) unexpected error: %v", tc.in, err)
			}
			if k != tc.wantKey || v != tc.wantVal {
				t.Fatalf("parseHeader(%q) = (%q, %q); want (%q, %q)", tc.in, k, v, tc.wantKey, tc.wantVal)
			}
		})
	}
}

func TestBuildHTTPClient_NoFlagsReturnsNil(t *testing.T) {
	t.Parallel()
	c, err := buildHTTPClient("", nil, "", 30*time.Second)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c != nil {
		t.Fatalf("expected nil client when no fetch flags set, got %v", c)
	}
}

func TestBuildHTTPClient_InvalidHeader(t *testing.T) {
	t.Parallel()
	_, err := buildHTTPClient("", []string{"no-colon"}, "", 30*time.Second)
	if err == nil {
		t.Fatalf("expected error for invalid header, got nil")
	}
}

func TestBuildHTTPClient_ProxySchemeValidation(t *testing.T) {
	t.Parallel()

	for _, proxy := range []string{"ftp://127.0.0.1:1", "socks4://127.0.0.1:1", "/no/scheme"} {
		_, err := buildHTTPClient("", nil, proxy, 30*time.Second)
		if !errors.Is(err, ErrInvalidProxyScheme) {
			t.Fatalf("proxy %q: expected ErrInvalidProxyScheme, got %v", proxy, err)
		}
	}

	for _, proxy := range []string{"http://127.0.0.1:8080", "https://127.0.0.1:8443", "socks5://127.0.0.1:1080"} {
		c, err := buildHTTPClient("", nil, proxy, 30*time.Second)
		if err != nil {
			t.Fatalf("proxy %q: unexpected error: %v", proxy, err)
		}
		if c == nil || c.client == nil {
			t.Fatalf("proxy %q: expected constructed client", proxy)
		}
	}
}

func TestBuildHTTPClient_MalformedProxyURLIsValidation(t *testing.T) {
	t.Parallel()

	_, err := buildHTTPClient("", nil, "http://[::1", 30*time.Second)
	if !errors.Is(err, ErrCLIUsage) {
		t.Fatalf("malformed proxy URL: expected ErrCLIUsage, got %v", err)
	}
	if got := exitCodeFor(err); got != exitValidation {
		t.Fatalf("malformed proxy URL: exitCodeFor = %d, want %d", got, exitValidation)
	}
}

// TestParseFromURL_UsesCustomClient verifies that standard HTTP settings built
// from CLI flags (User-Agent, custom header) actually reaches the upstream
// request when passed via defuddle.Options.Client.
func TestParseFromURL_UsesCustomClient(t *testing.T) {
	t.Parallel()

	var gotUA, gotXTest string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		gotXTest = r.Header.Get("X-Test")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>t</title></head><body><article><p>hello world from test fixture, long enough to score as content.</p></article></body></html>`))
	}))
	defer srv.Close()

	const customUA = "DefuddleCLITest/1.0"
	fetch, err := buildHTTPClient(customUA, []string{"X-Test: yes"}, "", 5*time.Second)
	if err != nil {
		t.Fatalf("buildHTTPClient: %v", err)
	}
	if fetch == nil {
		t.Fatalf("expected non-nil client when flags set")
	}

	opts := &defuddle.Options{Client: fetch.client, Headers: fetch.headers}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := defuddle.ParseFromURL(ctx, srv.URL, opts); err != nil {
		t.Fatalf("ParseFromURL: %v", err)
	}

	if gotUA != customUA {
		t.Errorf("User-Agent: got %q, want %q", gotUA, customUA)
	}
	if gotXTest != "yes" {
		t.Errorf("X-Test header: got %q, want %q", gotXTest, "yes")
	}
}

// TestParseFromURL_DefaultsPreservedWhenNoFlags ensures that when
// buildHTTPClient returns nil (no fetch flags), defuddle falls back to its
// own default client (UA starts with "Mozilla/5.0").
func TestParseFromURL_DefaultsPreservedWhenNoFlags(t *testing.T) {
	t.Parallel()

	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>t</title></head><body><article><p>hello world from test fixture, long enough to score as content.</p></article></body></html>`))
	}))
	defer srv.Close()

	fetch, err := buildHTTPClient("", nil, "", 30*time.Second)
	if err != nil {
		t.Fatalf("buildHTTPClient: %v", err)
	}
	if fetch != nil {
		t.Fatalf("expected nil client for no-flags case, got %v", fetch)
	}

	opts := &defuddle.Options{} // nil — defuddle uses its default

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := defuddle.ParseFromURL(ctx, srv.URL, opts); err != nil {
		t.Fatalf("ParseFromURL: %v", err)
	}

	if !strings.HasPrefix(gotUA, "Mozilla/5.0") {
		t.Errorf("default User-Agent: got %q, want prefix %q", gotUA, "Mozilla/5.0")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestBuildHTTPClient_RedirectIDNCredentialScoping(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name           string
		startURL       string
		redirectURL    string
		wantPreserved  bool
	}{
		{
			name:          "strips credentials on distinct IDN sigma redirect",
			startURL:      "https://βόλος.example/start",
			redirectURL:   "https://βόλοσ.example/steal",
			wantPreserved: false,
		},
		{
			name:          "preserves credentials on unicode to punycode redirect",
			startURL:      "https://bücher.example/start",
			redirectURL:   "https://xn--bcher-kva.example/final",
			wantPreserved: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fetch, err := buildHTTPClient("", []string{"Authorization: Bearer secret", "X-Secret: top"}, "", 5*time.Second)
			if err != nil {
				t.Fatalf("buildHTTPClient: %v", err)
			}

			var redirectedHeaders http.Header
			hop := 0
			fetch.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				hop++
				if hop == 1 {
					return &http.Response{
						StatusCode: http.StatusFound,
						Header:     http.Header{"Location": {tc.redirectURL}},
						Body:       http.NoBody,
						Request:    req,
					}, nil
				}
				redirectedHeaders = req.Header.Clone()
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": {"text/html; charset=utf-8"}},
					Body:       http.NoBody,
					Request:    req,
				}, nil
			})

			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, tc.startURL, nil)
			if err != nil {
				t.Fatalf("NewRequestWithContext: %v", err)
			}
			for key, values := range fetch.headers {
				for _, value := range values {
					req.Header.Add(key, value)
				}
			}

			resp, err := fetch.client.Do(req)
			if err != nil {
				t.Fatalf("Do: %v", err)
			}
			_ = resp.Body.Close()

			if hop != 2 {
				t.Fatalf("expected 2 hops, got %d", hop)
			}
			for _, name := range []string{"Authorization", "X-Secret"} {
				got := redirectedHeaders.Get(name)
				if tc.wantPreserved && got == "" {
					t.Errorf("redirected request missing %s", name)
				}
				if !tc.wantPreserved && got != "" {
					t.Errorf("redirected request leaked %s=%q", name, got)
				}
			}
		})
	}
}
