package render

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/chromedp/cdproto"
	"github.com/dotcommander/defuddle"
)

func TestRenderedHTMLCapRejectsWithoutPartialUTF8(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, html string
		limit      int
		tooLarge   bool
	}{
		{"exact UTF8", "é", 2, false}, {"split UTF8", "é", 1, true}, {"over ASCII", "abc", 2, true}, {"uncapped", "é", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cappedHTML(tc.html, tc.limit)
			if tc.tooLarge {
				if got != "" || !errors.Is(err, defuddle.ErrTooLarge) {
					t.Fatalf("got=%q err=%v", got, err)
				}
				return
			}
			if got != tc.html || err != nil {
				t.Fatalf("got=%q err=%v", got, err)
			}
		})
	}
}

func TestRenderContextErrorIdentity(t *testing.T) {
	t.Parallel()
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		err := renderContextError("https://example.com", cause)
		if !errors.Is(err, cause) || errors.Is(err, defuddle.ErrTimeout) != errors.Is(cause, context.DeadlineExceeded) {
			t.Fatalf("cause=%v err=%v", cause, err)
		}
	}
}

func TestRenderExpiredParentReturnsDeadlineWithoutChrome(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	doc, err := RenderHTML(ctx, "https://example.com", Config{ChromePath: "missing-chrome"})
	if doc != (Document{}) || !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, defuddle.ErrTimeout) || errors.Is(err, ErrChromeNotFound) {
		t.Fatalf("doc=%+v err=%v", doc, err)
	}
}

func TestScopedHeadersPreservesMultipleValues(t *testing.T) {
	t.Parallel()
	source, err := parseOrigin("https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	got := scopedHeaders(source, source.String(), nil, http.Header{
		"Authorization": {"Bearer tok"},
		"X-Multi":       {"a", "b"},
		"X-Empty":       nil,
	})
	values := make(http.Header)
	for _, header := range got {
		values.Set(header.Name, header.Value)
	}
	if len(got) != 2 || values.Get("Authorization") != "Bearer tok" || values.Get("X-Multi") != "a, b" {
		t.Fatalf("unexpected headers: %#v", values)
	}
	if got := scopedHeaders(source, source.String(), nil, nil); len(got) != 0 {
		t.Fatalf("unexpected headers: %#v", got)
	}
}

func TestIsAbortedInterceptionError(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"invalid interception id", &cdproto.Error{Code: -32602, Message: "Invalid InterceptionId."}, true},
		{"wrapped invalid params", fmt.Errorf("continue: %w", &cdproto.Error{Code: -32602, Message: "Invalid state"}), true},
		{"internal protocol error", &cdproto.Error{Code: -32000, Message: "Target closed"}, false},
		{"transport error", context.Canceled, false},
		{"nil error", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := isAbortedInterceptionError(tc.err); got != tc.want {
				t.Fatalf("isAbortedInterceptionError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
