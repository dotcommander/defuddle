package main

import (
	"context"
	"net/http"

	"github.com/dotcommander/defuddle"
	"github.com/dotcommander/defuddle/cmd/defuddle/internal/render"
)

// renderToHTML renders opts.Source to fully-rendered HTML under its own
// render-timeout context (independent of the fetch --timeout). Shared by the
// explicit --render path (renderAndParse) and the auto path (autoRenderAndParse)
// so the two never drift.
func renderToHTML(ctx context.Context, opts *ParseOptions, headers http.Header) (fetchedDocument, error) {
	if err := ctx.Err(); err != nil {
		return fetchedDocument{}, err
	}
	renderCtx, cancel := buildContext(ctx, opts.RenderTimeout)
	defer cancel()
	doc, err := render.RenderHTML(renderCtx, opts.Source, buildRenderConfig(opts, headers))
	if err != nil {
		return fetchedDocument{}, err
	}
	return fetchedDocument{HTML: doc.HTML, URL: doc.URL}, nil
}

// buildRenderConfig maps ParseOptions render flags and parsed fetch headers into a render.Config.
func buildRenderConfig(opts *ParseOptions, headers http.Header) render.Config {
	userAgent := opts.RenderUA
	var extraHeaders http.Header
	if len(headers) > 0 {
		extraHeaders = headers.Clone()
		if userAgent == "" {
			userAgent = extraHeaders.Get("User-Agent")
		}
		// Always drop User-Agent from custom headers so scopedHeaders never strips
		// Chrome's own User-Agent on cross-origin subrequests.
		extraHeaders.Del("User-Agent")
		if len(extraHeaders) == 0 {
			extraHeaders = nil
		}
	}
	if userAgent == "" && opts.UserAgent != "" {
		userAgent = opts.UserAgent
	}
	return render.Config{
		ChromePath:      opts.ChromePath,
		UserAgent:       userAgent,
		Proxy:           opts.Proxy,
		Headers:         extraHeaders,
		Wait:            render.WaitStrategy(opts.RenderWait),
		WaitForSelector: opts.RenderWaitFor,
		Settle:          opts.RenderSettle,
		MaxHTMLBytes:    maxInputSize,
	}
}

// effectiveAutoRenderOpts applies the auto-path render defaults. --render-auto
// escalates exactly on JS-shell pages, which hydrate after the load event, so
// an unset --render-wait escalates to networkidle; an explicit --render-wait
// value is honored unchanged on every path.
func effectiveAutoRenderOpts(opts *ParseOptions) *ParseOptions {
	effective := *opts
	if effective.RenderWait == "" {
		effective.RenderWait = "networkidle"
	}
	return &effective
}

// renderAndParse drives the chromedp render stage, then feeds the rendered HTML
// into the UNCHANGED library entrypoint defuddle.ParseFromString. The render
// deadline comes from opts.RenderTimeout, independent of the fetch --timeout.
func renderAndParse(ctx context.Context, opts *ParseOptions, defuddleOpts *defuddle.Options) (*defuddle.Result, error) {
	rendered, err := renderToHTML(ctx, opts, defuddleOpts.Headers)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parseOptions := *defuddleOpts
	if rendered.URL != "" {
		parseOptions.URL = rendered.URL
	}
	return defuddle.ParseFromString(ctx, rendered.HTML, &parseOptions)
}
