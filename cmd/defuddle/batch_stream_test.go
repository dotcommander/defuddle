package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dotcommander/defuddle"
)

var (
	errBatchTestParse      = errors.New("parse failed")
	errBatchTestIndividual = errors.New("individual failure")
	errBatchTestOutput     = errors.New("output failed")
	errBatchTestSecond     = errors.New("second failed")
)

func TestStreamBatchOrderedAndBounded(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	releaseFirst := make(chan struct{})
	started := make(chan string, 20)
	var output bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- streamBatch(ctx, io.NopCloser(strings.NewReader("first\nsecond\nthird\nfourth\n")), &output, 2, false,
			func(ctx context.Context, url string) (*defuddle.Result, error) {
				started <- url
				if url == "first" {
					select {
					case <-releaseFirst:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				return &defuddle.Result{Metadata: defuddle.Metadata{Title: url}}, nil
			})
	}()
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("initial requests did not start")
		}
	}
	select {
	case url := <-started:
		t.Fatalf("scheduled %q while the ordered window was full", url)
	case <-time.After(30 * time.Millisecond):
	}
	close(releaseFirst)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&output)
	for _, want := range []string{"first", "second", "third", "fourth"} {
		var result defuddle.Result
		if err := dec.Decode(&result); err != nil {
			t.Fatal(err)
		}
		if result.Title != want {
			t.Fatalf("got %q, want %q", result.Title, want)
		}
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		t.Fatalf("unexpected trailing output: %v", err)
	}
}

// The producer must not wait for EOF before delivering the first result.
func TestStreamBatchEmitsBeforeInputEOF(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	input, feed := io.Pipe()
	t.Cleanup(func() { _ = feed.Close() })
	output, sink := io.Pipe()
	t.Cleanup(func() { _ = output.Close() })
	done := make(chan error, 1)
	go func() {
		defer func() { _ = sink.Close() }()
		done <- streamBatch(ctx, input, sink, 2, false,
			func(context.Context, string) (*defuddle.Result, error) {
				return &defuddle.Result{Metadata: defuddle.Metadata{Title: "first"}}, nil
			})
	}()
	if _, err := fmt.Fprintln(feed, "first"); err != nil {
		t.Fatal(err)
	}
	var result defuddle.Result
	if err := json.NewDecoder(output).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Title != "first" {
		t.Fatalf("got %q", result.Title)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want cancellation", err)
	}
}

func TestStreamBatchCallerCancellationIsTerminal(t *testing.T) {
	t.Parallel()
	for _, continueOnError := range []bool{false, true} {
		t.Run(fmt.Sprint(continueOnError), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			started := make(chan struct{})
			var output bytes.Buffer
			done := make(chan error, 1)
			go func() {
				done <- streamBatch(ctx, io.NopCloser(strings.NewReader("first\nsecond\n")), &output, 1, continueOnError,
					func(ctx context.Context, _ string) (*defuddle.Result, error) {
						close(started)
						<-ctx.Done()
						return nil, ctx.Err()
					})
			}()
			<-started
			cancel()
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("got %v, want context.Canceled", err)
				}
				if output.Len() != 0 {
					t.Fatalf("cancellation encoded as a row: %s", &output)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("canceled batch did not return")
			}
		})
	}
}

func TestBatchTimeoutIncludesBlockedStdin(t *testing.T) {
	// Do not parallelize replacement of the process handle.
	input, feed, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = feed.Close() })
	t.Cleanup(func() { _ = input.Close() })
	original := os.Stdin
	os.Stdin = input
	defer func() { os.Stdin = original }()
	opts := BatchOptions{Concurrency: 1, Timeout: 30 * time.Millisecond, ContinueOnError: true}
	done := make(chan error, 1)
	go func() { done <- opts.Run(t.Context(), defaultDeps()) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v, want deadline exceeded", err)
		}
	case <-time.After(3 * time.Second):
		_ = input.Close()
		t.Fatal("batch deadline did not interrupt stdin")
	}
}

func TestStreamBatchStopsSchedulingOnParseFailure(t *testing.T) {
	t.Parallel()
	sentinel := errBatchTestParse
	var calls atomic.Int32
	err := streamBatch(context.Background(), io.NopCloser(strings.NewReader(strings.Repeat("url\n", 1000))), io.Discard, 1, false,
		func(context.Context, string) (*defuddle.Result, error) {
			calls.Add(1)
			return nil, sentinel
		})
	if !errors.Is(err, sentinel) {
		t.Fatalf("got %v, want parse failure", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("started %d requests after terminal failure", calls.Load())
	}
}

func TestStreamBatchContinueOnIndividualError(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	err := streamBatch(context.Background(), io.NopCloser(strings.NewReader("bad\ngood\n")), &output, 2, true,
		func(_ context.Context, url string) (*defuddle.Result, error) {
			if url == "bad" {
				return nil, errBatchTestIndividual
			}
			return &defuddle.Result{Metadata: defuddle.Metadata{Title: url}}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&output)
	var failed map[string]string
	if err := dec.Decode(&failed); err != nil {
		t.Fatal(err)
	}
	if failed["url"] != "bad" || failed["error"] != "individual failure" {
		t.Fatalf("unexpected error row: %v", failed)
	}
	var result defuddle.Result
	if err := dec.Decode(&result); err != nil || result.Title != "good" {
		t.Fatalf("unexpected success row: %v, %v", result, err)
	}
}

type batchFailWriter struct{ err error }

func (w batchFailWriter) Write([]byte) (int, error) { return 0, w.err }

func TestStreamBatchStopsSchedulingOnOutputFailure(t *testing.T) {
	t.Parallel()
	sentinel := errBatchTestOutput
	calls := 0
	err := streamBatch(context.Background(), io.NopCloser(strings.NewReader("first\nsecond\n")), batchFailWriter{sentinel}, 1, false,
		func(context.Context, string) (*defuddle.Result, error) {
			calls++
			return &defuddle.Result{}, nil
		})
	if !errors.Is(err, sentinel) || calls != 1 {
		t.Fatalf("got err=%v calls=%d", err, calls)
	}
}

func TestStreamBatchFatalErrorPreservesOrderedPrefix(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	releaseFirst := make(chan struct{})
	failedSecond := make(chan struct{})
	sentinel := errBatchTestSecond
	var calls atomic.Int32
	var output bytes.Buffer
	input := &batchCloseSignalReader{Reader: strings.NewReader("first\nsecond\nthird\n"), closed: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		done <- streamBatch(ctx, input, &output, 2, false,
			func(ctx context.Context, url string) (*defuddle.Result, error) {
				calls.Add(1)
				if url == "second" {
					close(failedSecond)
					return nil, sentinel
				}
				if url == "first" {
					select {
					case <-releaseFirst:
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				return &defuddle.Result{Metadata: defuddle.Metadata{Title: url}}, nil
			})
	}()
	select {
	case <-failedSecond:
	case <-ctx.Done():
		t.Fatal("second request did not fail")
	}
	select {
	case <-input.closed:
	case <-ctx.Done():
		t.Fatal("failure did not stop input")
	}
	close(releaseFirst)
	if err := <-done; !errors.Is(err, sentinel) {
		t.Fatalf("got %v, want second failure", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("scheduled %d requests, want 2", calls.Load())
	}
	dec := json.NewDecoder(&output)
	var first defuddle.Result
	if err := dec.Decode(&first); err != nil || first.Title != "first" {
		t.Fatalf("missing ordered prefix: %+v, %v", first, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		t.Fatalf("unexpected output after fatal failure: %v", err)
	}
}

// Signals the producer shutdown without using timing to order the fatal test.
type batchCloseSignalReader struct {
	io.Reader
	closed chan struct{}
	once   sync.Once
}

func (r *batchCloseSignalReader) Close() error {
	r.once.Do(func() { close(r.closed) })
	return nil
}

func TestBatchGenericReaderClosedOnce(t *testing.T) {
	t.Parallel()
	input, feed := io.Pipe()
	t.Cleanup(func() { _ = feed.Close() })
	counted := &batchCountCloseReader{ReadCloser: input}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err := streamBatch(ctx, counted, io.Discard, 1, true,
		func(context.Context, string) (*defuddle.Result, error) { return &defuddle.Result{}, nil })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	if counted.closes.Load() != 1 {
		t.Fatalf("closed reader %d times", counted.closes.Load())
	}
}

type batchCountCloseReader struct {
	io.ReadCloser
	closes atomic.Int32
}

func (r *batchCountCloseReader) Close() error {
	r.closes.Add(1)
	return r.ReadCloser.Close()
}
