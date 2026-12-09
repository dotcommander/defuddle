package defuddle_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dotcommander/defuddle"
)

type borrowedBody struct {
	io.Reader
	closed bool
}

func (b *borrowedBody) Close() error { b.closed = true; return nil }

func TestParseResponseBorrowsBodyAndReturnsHTTPMetadata(t *testing.T) {
	body := &borrowedBody{Reader: strings.NewReader("<p>caf\xe9 <a href='usage'>Read more</a></p>")}
	req := httptest.NewRequest(http.MethodGet, "https://example.org/docs/index", nil)
	resp := &http.Response{Request: req, Body: body, StatusCode: http.StatusOK, Header: make(http.Header)}
	resp.Header.Set("Content-Type", "text/html; charset=iso-8859-1")
	resp.Header.Set("ETag", `"rev-1"`)
	resp.Header.Set("Last-Modified", "Tue, 08 Dec 2026 12:30:00 GMT")
	opts := &defuddle.Options{PreserveBody: true}
	got, err := defuddle.ParseResponse(t.Context(), resp, opts)
	if err != nil {
		t.Fatal(err)
	}
	want := defuddle.HTTPMetadata{URL: req.URL.String(), StatusCode: 200, ETag: `"rev-1"`, LastModified: resp.Header.Get("Last-Modified")}
	if got.HTTP == nil || *got.HTTP != want || body.closed || opts.URL != "" {
		t.Fatalf("metadata=%+v closed=%v options.URL=%q", got.HTTP, body.closed, opts.URL)
	}
	if !strings.Contains(got.Content, "café") || !strings.Contains(got.Content, "https://example.org/docs/usage") {
		t.Fatal(got.Content)
	}
	encoded, err := json.Marshal(got)
	if err != nil || strings.Contains(string(encoded), "rev-1") {
		t.Fatalf("unexpected article JSON: %s (%v)", encoded, err)
	}
}

func TestParseResponseBoundaries(t *testing.T) {
	const capBytes = 5 << 20
	for _, tc := range []struct {
		name    string
		status  int
		mime    string
		length  int64
		payload string
		want    error
	}{
		{"304", 304, "", 0, "", defuddle.ErrNotModified},
		{"429", 429, "", 0, "", defuddle.ErrHTTPStatus},
		{"type", 200, "application/pdf", 0, "", defuddle.ErrNotHTML},
		{"length", 200, "text/html", capBytes + 1, "", defuddle.ErrTooLarge},
		{"stream", 200, "text/html", -1, strings.Repeat("x", capBytes+1), defuddle.ErrTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &borrowedBody{Reader: strings.NewReader(tc.payload)}
			resp := &http.Response{StatusCode: tc.status, ContentLength: tc.length, Body: b, Header: make(http.Header)}
			resp.Header.Set("Content-Type", tc.mime)
			resp.Header.Set("Retry-After", "60")
			_, err := defuddle.ParseResponse(t.Context(), resp, nil)
			if !errors.Is(err, tc.want) || b.closed {
				t.Fatalf("err=%v closed=%v", err, b.closed)
			}
			if tc.status == 429 {
				var status *defuddle.HTTPStatusError
				if !errors.As(err, &status) || status.StatusCode != 429 || status.RetryAfter != "60" {
					t.Fatalf("status=%+v", status)
				}
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := defuddle.ParseResponse(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestParseFromURLCacheRevalidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = io.WriteString(w, "<article><p>Version one.</p></article>")
	}))
	defer server.Close()
	result, err := defuddle.ParseFromURL(t.Context(), server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.HTTP == nil || result.HTTP.ETag != `"v1"` {
		t.Fatalf("HTTP=%+v", result.HTTP)
	}
	_, err = defuddle.ParseFromURL(t.Context(), server.URL, &defuddle.Options{Headers: http.Header{"If-None-Match": {result.HTTP.ETag}}})
	if !errors.Is(err, defuddle.ErrNotModified) {
		t.Fatal(err)
	}
}

func TestPreserveBodyKeepsSiblingsAndSanitizes(t *testing.T) {
	const page = `<body><aside>Sidebar</aside><main><p>Release notes</p><script>window.unsafeMarker()</script></main></body>`
	for _, selector := range []string{"", "main", "article.missing"} {
		got, err := defuddle.ParseFromString(t.Context(), page, &defuddle.Options{PreserveBody: true, ContentSelector: selector})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(got.Content, "Sidebar") != (selector != "main") || !strings.Contains(got.Content, "Release notes") || strings.Contains(got.Content, "unsafeMarker") || got.HTTP != nil {
			t.Fatalf("selector %q: %+v", selector, got)
		}
	}
}
