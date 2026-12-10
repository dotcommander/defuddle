package render

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/chromedp/cdproto"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/dotcommander/defuddle/cmd/defuddle/internal/origin"
)

var errInvalidRenderOrigin = errors.New("render requires an HTTP(S) origin")

func parseOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if !origin.Same(u, u) {
		return nil, errInvalidRenderOrigin
	}
	return u, nil
}

// Fetch overrides apply to one hop only. Never install credentials globally via
// Network.setExtraHTTPHeaders: Chrome would also send them to foreign origins.
func interceptHeaders(ctx context.Context, t *chromedp.Target, source *url.URL, custom http.Header, fail context.CancelCauseFunc) error {
	// cdp.Events subscribes synchronously before Fetch.enable or navigation.
	// The consumer may start later: its subscription buffers paused requests.
	events := cdp.Events(ctx, t, fetch.RequestPaused)
	go func() {
		for ev, err := range events {
			if err != nil {
				if ctx.Err() == nil {
					fail(err)
				}
				return
			}
			headers := scopedHeaders(source, ev.Request.URL, ev.Request.Headers, custom)
			_, err = cdp.Call(ctx, t, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: ev.RequestID, Headers: headers})
			if err != nil {
				if isAbortedInterceptionError(err) {
					continue
				}
				if ctx.Err() == nil {
					fail(err)
				}
				return
			}
		}
	}()
	_, err := cdp.Call(ctx, t, fetch.Enable, fetch.EnableParams{})
	return err
}

// isAbortedInterceptionError reports whether err is a per-request CDP
// InvalidParams (-32602) error returned when Chrome aborts a paused subrequest
// before Fetch.continueRequest arrives.
func isAbortedInterceptionError(err error) bool {
	cdpErr, ok := errors.AsType[*cdproto.Error](err)
	return ok && cdpErr.Code == -32602
}

func scopedHeaders(source *url.URL, raw string, existing network.Headers, custom http.Header) []*fetch.HeaderEntry {
	dest, err := parseOrigin(raw)
	same := err == nil && origin.Same(dest, source)
	// Remove configured names even on foreign requests: a redirect can retain
	// browser-provided headers whose names collide with the custom credentials.
	out := make([]*fetch.HeaderEntry, 0, len(existing)+len(custom))
	for name, value := range existing {
		configured := false
		for key := range custom {
			if strings.EqualFold(key, name) {
				configured = true
				break
			}
		}
		if !configured {
			out = append(out, &fetch.HeaderEntry{Name: name, Value: fmt.Sprint(value)})
		}
	}
	if same {
		for name, values := range custom {
			if len(values) > 0 {
				out = append(out, &fetch.HeaderEntry{Name: name, Value: strings.Join(values, ", ")})
			}
		}
	}
	return out
}
