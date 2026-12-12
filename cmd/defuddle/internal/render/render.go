// Package render drives an existing Chrome/Chromium over CDP (chromedp) to
// produce fully-rendered HTML for JS-heavy pages. It bundles no browser; if no
// Chrome binary is found it returns ErrChromeNotFound with remediation guidance.
package render

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/dotcommander/defuddle"
	"github.com/dotcommander/defuddle/cmd/defuddle/internal/diagnostic"
)

// WaitStrategy selects when the rendered HTML snapshot is taken.
type WaitStrategy string

const (
	// WaitLoad snapshots after the page load event.
	WaitLoad WaitStrategy = "load"
	// WaitIdle snapshots after a network-idle settle delay.
	WaitIdle WaitStrategy = "networkidle"
)

// ErrChromeNotFound is returned when chromedp cannot locate a Chrome/Chromium
// binary. The message tells the user how to install Chrome or point at one.
var ErrChromeNotFound = errors.New("chrome/chromium not found: install Google Chrome or Chromium, or set --chrome-path to an existing executable")

// Config holds render-stage settings sourced from CLI flags (never hardcoded).
// Zero values mean "use chromedp defaults" so an unset flag changes nothing.
type Config struct {
	// ChromePath overrides the Chrome executable path. Empty => chromedp auto-detects.
	ChromePath string
	// UserAgent overrides the navigator user-agent. Empty => Chrome default.
	UserAgent string
	// Proxy configures Chrome's --proxy-server flag. Empty => no proxy override.
	Proxy string
	// Headers specifies extra HTTP headers sent only to the original URL origin,
	// including same-origin subrequests and redirect hops. Empty => no extra headers.
	Headers http.Header
	// Wait selects the snapshot point. Empty => WaitLoad.
	Wait WaitStrategy
	// IdleDelay is the settle delay applied for WaitIdle. Zero => 500ms when WaitIdle.
	IdleDelay time.Duration
	// WaitForSelector, when non-empty, blocks until a node matching this CSS
	// selector becomes visible before the snapshot (bounded by the render
	// timeout). Useful for tables hydrated by JS after the load event.
	WaitForSelector string
	// Settle, when > 0, sleeps this long after the wait strategy and before the
	// snapshot — a crude delay for SPAs that have no stable selector to wait on.
	// Applies regardless of Wait strategy and independently of IdleDelay.
	Settle time.Duration
	// MaxHTMLBytes caps the rendered HTML returned. Zero => no extra cap
	// (ParseFromString does not enforce a downstream size cap).
	MaxHTMLBytes int
}

// Document holds the rendered HTML and final frame URL from RenderHTML.
type Document struct {
	HTML string
	URL  string
}

// RenderHTML navigates Chrome to url under the caller's ctx (which MUST carry
// the nav/render deadline), waits per cfg.Wait, and returns
// document.documentElement.outerHTML along with the final frame URL. The
// caller's ctx bounds the whole operation; RenderHTML adds no deadline of its own.
func RenderHTML(ctx context.Context, url string, cfg Config) (Document, error) {
	if err := ctx.Err(); err != nil {
		return Document{}, renderContextError(url, err)
	}
	allocOpts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	if cfg.ChromePath != "" {
		allocOpts = append(allocOpts, chromedp.ExecPath(cfg.ChromePath))
	}
	if cfg.UserAgent != "" {
		allocOpts = append(allocOpts, chromedp.UserAgent(cfg.UserAgent))
	}
	if cfg.Proxy != "" {
		allocOpts = append(allocOpts, chromedp.ProxyServer(cfg.Proxy))
	}

	allocCtx, cancelAlloc := chromedp.NewExecAllocator(ctx, allocOpts...)
	defer cancelAlloc()
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx,
		chromedp.WithErrorf(func(format string, args ...any) {
			msg := fmt.Sprintf(format, args...)
			if strings.Contains(msg, "could not unmarshal event") {
				return
			}
			fmt.Fprintf(os.Stderr, "%s\n", msg)
		}),
	)
	defer cancelBrowser()

	renderCtx, cancelRender := context.WithCancelCause(browserCtx)
	defer cancelRender(nil)
	var idle *networkIdle
	var tasks []chromedp.Action[chromedp.Void]
	tasks = append(tasks, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		if len(cfg.Headers) > 0 {
			origin, err := parseOrigin(url)
			if err != nil {
				return err
			}
			if err := interceptHeaders(ctx, t, origin, cfg.Headers.Clone(), cancelRender); err != nil {
				return err
			}
		}
		if cfg.Wait == WaitIdle {
			idle = newNetworkIdle()
			idle.observe(ctx, t, cancelRender)
			_, err := cdp.Call(ctx, t, network.Enable, network.EnableParams{})
			return err
		}
		return nil
	}))
	tasks = append(tasks, chromedp.Navigate(url))
	if cfg.Wait == WaitIdle {
		delay := cfg.IdleDelay
		if delay <= 0 {
			delay = 500 * time.Millisecond
		}
		tasks = append(tasks, chromedp.Func(func(ctx context.Context, _ *chromedp.Target) error {
			return idle.wait(ctx, delay)
		}))
	}
	if cfg.Settle > 0 {
		tasks = append(tasks, chromedp.Sleep(cfg.Settle))
	}
	if cfg.WaitForSelector != "" {
		tasks = append(tasks, chromedp.WaitVisible(chromedp.CSS(cfg.WaitForSelector)))
	}
	err := chromedp.Do(renderCtx, tasks...)
	var snapshot htmlSnapshot
	if err == nil {
		snapshot, err = chromedp.Run(renderCtx, isolatedSnapshot(cfg.MaxHTMLBytes))
		if err == nil && snapshot.TooLarge {
			return Document{}, fmt.Errorf("rendered HTML exceeds %d bytes: %w", cfg.MaxHTMLBytes, defuddle.ErrTooLarge)
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return Document{}, renderContextError(url, ctx.Err())
		}
		if cause := context.Cause(renderCtx); cause != nil {
			err = cause
		}
		// chromedp surfaces a missing/unstartable browser as an exec error.
		if isChromeStartFailure(err) {
			return Document{}, fmt.Errorf("%w: %w", ErrChromeNotFound, err)
		}
		return Document{}, fmt.Errorf("render %s: %w", diagnostic.URL(url), diagnostic.Error(err))
	}

	capped, err := cappedHTML(snapshot.HTML, cfg.MaxHTMLBytes)
	if err != nil {
		return Document{}, err
	}
	finalURL := snapshot.URL
	if finalURL == "" {
		finalURL = url
	}
	return Document{HTML: capped, URL: finalURL}, nil
}

// isChromeStartFailure reports whether err indicates Chrome could not be
// located or launched (as opposed to a navigation/runtime error).
func isChromeStartFailure(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "executable file not found") ||
		strings.Contains(msg, "no such file or directory") ||
		strings.Contains(msg, "exec:") ||
		strings.Contains(msg, "failed to start")
}

func cappedHTML(html string, limit int) (string, error) {
	if limit > 0 && len(html) > limit {
		return "", fmt.Errorf("rendered HTML exceeds %d bytes: %w", limit, defuddle.ErrTooLarge)
	}
	return html, nil
}

func renderContextError(url string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		err = errors.Join(defuddle.ErrTimeout, err)
	}
	return fmt.Errorf("render %s: %w", diagnostic.URL(url), err)
}
