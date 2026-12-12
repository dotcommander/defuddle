// Package main: batch subcommand.
//
// runBatch streams URLs line-by-line from stdin or --input. Streaming (vs
// io.ReadAll) bounds memory for large URL lists; a bounded scanner buffer
// caps any single line so a pathological input cannot OOM the process.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/dotcommander/defuddle"
	"github.com/dotcommander/defuddle/cmd/defuddle/internal/diagnostic"
)

// maxURLLineSize bounds one input line for batch mode. URLs in practice are
// well under 8 KiB; anything larger is treated as malformed input and
// surfaced as a bufio.ErrTooLong error rather than silently truncated.
const maxURLLineSize = 64 * 1024

type BatchOptions struct {
	Input           string        `short:"i" help:"Read URLs from file instead of stdin."`
	Concurrency     int           `short:"c" default:"5" help:"Maximum concurrent requests."`
	Markdown        bool          `short:"m" help:"Include markdown in output."`
	ContinueOnError bool          `name:"continue-on-error" help:"Continue processing on individual URL errors."`
	Timeout         time.Duration `help:"Overall batch timeout; 0 disables."`
}

func (opts *BatchOptions) Run(parent context.Context, deps *Deps) error {
	if parent == nil {
		parent = context.Background()
	}
	if err := parent.Err(); err != nil {
		return err
	}
	if err := validateConcurrency(opts.Concurrency); err != nil {
		return err
	}
	deps = deps.normalize()

	ctx, cancel := buildContext(parent, opts.Timeout)
	defer cancel()

	reader := deps.Stdin
	if opts.Input != "" {
		if err := validateFilePath(opts.Input); err != nil {
			return err
		}
		f, err := openBatchInput(ctx, opts.Input)
		if err != nil {
			return fmt.Errorf("opening input file: %w", err)
		}
		defer func() { _ = f.Close() }()
		reader = f
	}

	parseOpts := &defuddle.Options{
		Markdown:         opts.Markdown,
		SeparateMarkdown: opts.Markdown,
		MaxConcurrency:   opts.Concurrency,
	}
	return streamBatch(ctx, reader, deps.Stdout, opts.Concurrency, opts.ContinueOnError,
		func(ctx context.Context, url string) (*defuddle.Result, error) {
			result, err := defuddle.ParseFromURL(ctx, url, parseOpts)
			if err == nil && opts.Markdown && result.ContentMarkdown == nil {
				return nil, errMarkdownUnavailable
			}
			return result, err
		})
}

// streamBatch closes generic readers to interrupt reads, but borrows *os.File
// handles through context-aware adapters. parse must honor cancellation.
func streamBatch(ctx context.Context, input io.ReadCloser, output io.Writer, concurrency int,
	continueOnError bool, parse func(context.Context, string) (*defuddle.Result, error),
) error {
	if err := validateConcurrency(concurrency); err != nil {
		return err
	}
	workCtx, cancel := context.WithCancel(ctx)
	scheduleCtx, stopScheduling := context.WithCancel(workCtx)
	reader, closeInput := batchReader(scheduleCtx, input)
	writer := batchWriter(workCtx, output)
	closed := make(chan struct{})
	var closeOnce sync.Once
	closeReader := func() { closeOnce.Do(func() { closeInput(); close(closed) }) }
	stopClose := context.AfterFunc(scheduleCtx, closeReader)
	var workers sync.WaitGroup
	defer func() {
		cancel()
		stopScheduling()
		if stopClose() {
			closeReader()
		}
		<-closed
		workers.Wait()
	}()

	urls := make(chan string)
	scanDone := make(chan error, 1)
	workers.Go(func() {
		defer close(urls)
		scanner := newBatchScanner(reader)
		for scanner.Scan() {
			url := strings.TrimSpace(scanner.Text())
			if url == "" || strings.HasPrefix(url, "#") {
				continue
			}
			select {
			case urls <- url:
			case <-scheduleCtx.Done():
				scanDone <- nil
				return
			}
		}
		if scheduleCtx.Err() != nil {
			scanDone <- nil
		} else {
			scanDone <- batchScanError(scanner.Err())
		}
	})

	type completed struct {
		index int
		value defuddle.URLResult
	}
	results := make(chan completed)
	pending := make(map[int]defuddle.URLResult)
	next, dispatched := 0, 0
	inputDone := false
	enc := json.NewEncoder(writer)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		// A permit is retained until ordered emission. No allocation or worker
		// count depends on c until that many URLs actually arrive.
		var incoming <-chan string
		if !inputDone && scheduleCtx.Err() == nil && dispatched-next < concurrency {
			incoming = urls
		}
		if (inputDone || scheduleCtx.Err() != nil) && next == dispatched {
			if dispatched == 0 {
				return ErrNoURLs
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case url, ok := <-incoming:
			if !ok {
				inputDone = true
				if err := <-scanDone; err != nil {
					return err
				}
				continue
			}
			if scheduleCtx.Err() != nil {
				continue
			}
			index := dispatched
			dispatched++
			workers.Go(func() {
				result, err := parse(workCtx, url)
				if err != nil && !continueOnError {
					// Earlier requests retain their context so the fatal error
					// preserves the same ordered prefix as ordinary output.
					stopScheduling()
				}
				select {
				case results <- completed{index, defuddle.URLResult{URL: url, Result: result, Err: err}}:
				case <-workCtx.Done():
				}
			})
		case r := <-results:
			pending[r.index] = r.value
			for {
				value, ok := pending[next]
				if !ok {
					break
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				if err := encodeBatchResult(enc, value, continueOnError); err != nil {
					return err
				}
				delete(pending, next)
				next++
			}
		}
	}
}

func newBatchScanner(reader io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), maxURLLineSize)
	return scanner
}

func batchScanError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, bufio.ErrTooLong) {
		return fmt.Errorf("%w: reading input: scanning input: %w", ErrCLIUsage, err)
	}
	return fmt.Errorf("reading input: scanning input: %w", err)
}

// batchReader borrows process/file handles. Generic readers are owned by this
// invocation because closing is their only available read interruption API.
func batchReader(ctx context.Context, input io.ReadCloser) (io.Reader, func()) {
	if file, ok := input.(*os.File); ok {
		if info, err := file.Stat(); err == nil && info.Mode().IsRegular() {
			return batchRegularReader{ctx, file}, func() {}
		}
		return &batchFileReader{ctx: ctx, file: file}, func() {}
	}
	return input, func() { _ = input.Close() }
}

func batchWriter(ctx context.Context, output io.Writer) io.Writer {
	if file, ok := output.(*os.File); ok {
		if info, err := file.Stat(); err == nil && info.Mode().IsRegular() {
			return batchRegularWriter{ctx, file}
		}
		return batchFileWriter{ctx, file}
	}
	return output
}

// Regular files keep normal Go I/O and full-size writes. Cancellation is
// checked between operations; local file I/O does not wait for pipe peers.
type batchRegularReader struct {
	ctx  context.Context
	file *os.File
}

func (r batchRegularReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.file.Read(p)
}

type batchRegularWriter struct {
	ctx  context.Context
	file *os.File
}

func (w batchRegularWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.file.Write(p)
}

func encodeBatchResult(enc *json.Encoder, r defuddle.URLResult, continueOnError bool) error {
	if r.Err != nil {
		label := r.URL
		cause := r.Err
		if strings.ContainsAny(label, ":?@#") {
			label = diagnostic.URL(label)
			cause = diagnostic.Error(cause)
		}
		if !continueOnError {
			return fmt.Errorf("error parsing %s: %w", label, cause)
		}
		if err := enc.Encode(map[string]string{"url": label, "error": cause.Error()}); err != nil {
			return fmt.Errorf("encoding error result: %w", err)
		}
		return nil
	}
	if err := enc.Encode(r.Result); err != nil {
		return fmt.Errorf("encoding result for %s: %w", r.URL, err)
	}
	return nil
}

// validateConcurrency reports whether a --concurrency value is usable.
func validateConcurrency(concurrency int) error {
	if concurrency < 1 {
		return fmt.Errorf("%w: got %d", ErrInvalidConcurrency, concurrency)
	}
	return nil
}
