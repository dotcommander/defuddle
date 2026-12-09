package defuddle

import (
	"context"
	"iter"
	"sync"
	"sync/atomic"

	"golang.org/x/sync/errgroup"
)

// URLResult pairs a URL with its extraction result or error.
type URLResult struct {
	URL    string
	Result *Result
	Err    error
}

// ParseFromURLs fetches and parses multiple URLs concurrently.
// MaxConcurrency in options controls parallelism (default 5).
// Each item uses its final response URL as the document base, ignoring a shared
// Options.URL override; URLResult.URL always retains the submitted URL.
func ParseFromURLs(ctx context.Context, urls []string, options *Options) []URLResult {
	if options == nil {
		options = &Options{}
	}
	limit := options.MaxConcurrency
	if limit <= 0 {
		limit = 5
	}

	results := make([]URLResult, len(urls))

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(limit)
	for i, u := range urls {
		// each slot owns its own error; never short-circuit the group
		g.Go(func() error {
			// Copy options per URL so URL field doesn't collide
			opts := *options
			opts.URL = ""
			result, err := ParseFromURL(gctx, u, &opts)
			results[i] = URLResult{URL: u, Result: result, Err: err}
			return nil
		})
	}
	_ = g.Wait()
	return results
}

// ParseFromURLsSeq yields URL results as parsing completes, paired with their
// original input indexes. Each invocation starts a fresh batch. MaxConcurrency
// controls the worker count (default 5), and each page uses its response URL as
// its document base, ignoring Options.URL as ParseFromURLs does.
//
// Cancellation stops the sequence, so some inputs may have no yielded result.
// Breaking iteration cancels outstanding work and waits for all workers before
// returning. Custom HTTP transports must honor request context cancellation.
// The caller must not modify urls or options while iterating.
func ParseFromURLsSeq(ctx context.Context, urls []string, options *Options) iter.Seq2[int, URLResult] {
	opts := Options{}
	if options != nil {
		opts = *options
	}
	opts.URL = ""
	limit := opts.MaxConcurrency
	if limit <= 0 {
		limit = 5
	}
	limit = min(limit, len(urls))

	return func(yield func(int, URLResult) bool) {
		if len(urls) == 0 || ctx.Err() != nil {
			return
		}
		batchCtx, cancel := context.WithCancel(ctx)
		var workers sync.WaitGroup
		var next atomic.Int64
		type indexedResult struct {
			index  int
			result URLResult
		}
		completed := make(chan indexedResult)
		workers.Add(limit)
		for range limit {
			go func() {
				defer workers.Done()
				for batchCtx.Err() == nil {
					index := int(next.Add(1) - 1)
					if index >= len(urls) {
						return
					}
					result, err := ParseFromURL(batchCtx, urls[index], &opts)
					item := indexedResult{index, URLResult{URL: urls[index], Result: result, Err: err}}
					select {
					case completed <- item:
					case <-batchCtx.Done():
						return
					}
				}
			}()
		}
		done := make(chan struct{})
		go func() {
			workers.Wait()
			close(completed)
			close(done)
		}()
		defer func() {
			cancel()
			<-done
		}()
		for item := range completed {
			if batchCtx.Err() != nil || !yield(item.index, item.result) {
				return
			}
		}
	}
}
