//go:build unix

package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dotcommander/defuddle"
	"golang.org/x/sys/unix"
)

func TestBatchInheritedBlockingInputCancellation(t *testing.T) {
	t.Parallel()
	descriptors := make([]int, 2)
	if err := unix.Pipe(descriptors); err != nil {
		t.Fatal(err)
	}
	input := os.NewFile(uintptr(descriptors[0]), "inherited-input")
	t.Cleanup(func() { _ = input.Close() })
	t.Cleanup(func() { _ = unix.Close(descriptors[1]) })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err := streamBatch(ctx, input, io.Discard, 1, true,
		func(context.Context, string) (*defuddle.Result, error) { t.Error("unexpected parse"); return nil, nil })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	if _, err := input.Stat(); err != nil {
		t.Fatalf("closed inherited stdin: %v", err)
	}
}

func TestBatchStalledOutputDeadline(t *testing.T) {
	t.Parallel()
	descriptors := make([]int, 2)
	if err := unix.Pipe(descriptors); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Close(descriptors[0]) })
	output := os.NewFile(uintptr(descriptors[1]), "inherited-output")
	t.Cleanup(func() { _ = output.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	err := streamBatch(ctx, io.NopCloser(strings.NewReader("url\n")), output, 1, false,
		func(context.Context, string) (*defuddle.Result, error) {
			return &defuddle.Result{Metadata: defuddle.Metadata{Title: strings.Repeat("x", 4*1024*1024)}}, nil
		})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	if _, err := output.Stat(); err != nil {
		t.Fatalf("closed inherited stdout: %v", err)
	}
}

func TestBatchFIFOFirstWriterAndCancellation(t *testing.T) {
	t.Parallel()
	sentinel := errBatchTestParse
	for _, test := range []struct {
		name     string
		writer   bool
		content  string
		parseErr error
		want     error
	}{
		{name: "no writer", want: context.DeadlineExceeded},
		{name: "empty writer", writer: true, want: ErrNoURLs},
		{name: "nonempty writer", writer: true, content: "first\n"},
		{name: "fatal parse while writer stays open", writer: true, content: "first\n", parseErr: sentinel, want: sentinel},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "urls")
			if err := unix.Mkfifo(path, 0600); err != nil {
				t.Fatal(err)
			}
			timeout := 3 * time.Second
			if !test.writer {
				timeout = 30 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			input, err := openBatchInput(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = input.Close() })
			writerDone := make(chan error, 1)
			releaseWriter := make(chan struct{})
			var releaseOnce sync.Once
			release := func() { releaseOnce.Do(func() { close(releaseWriter) }) }
			defer release()
			if test.writer {
				go func() {
					var fd int
					for {
						var err error
						fd, err = unix.Open(path, unix.O_WRONLY|unix.O_NONBLOCK, 0)
						if err == nil {
							break
						}
						if !errors.Is(err, unix.ENXIO) {
							writerDone <- err
							return
						}
						select {
						case <-ctx.Done():
							writerDone <- ctx.Err()
							return
						case <-time.After(time.Millisecond):
						}
					}
					writer := os.NewFile(uintptr(fd), "FIFO writer")
					_, err := io.WriteString(writer, test.content)
					if test.parseErr != nil {
						<-releaseWriter
					}
					_ = writer.Close()
					writerDone <- err
				}()
			}
			var output bytes.Buffer
			err = streamBatch(ctx, input, &output, 1, false,
				func(context.Context, string) (*defuddle.Result, error) {
					return &defuddle.Result{Metadata: defuddle.Metadata{Title: "first"}}, test.parseErr
				})
			if !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
			child := input.(*batchFIFOReader)
			if child.command.ProcessState == nil {
				t.Fatal("FIFO child was not reaped")
			}
			release()
			if test.writer {
				if err := <-writerDone; err != nil {
					t.Fatal(err)
				}
			}
			if test.want == nil && !strings.Contains(output.String(), "first") {
				t.Fatalf("missing FIFO result: %s", &output)
			}
		})
	}
}

func TestBatchPreservesFileHandlesAndFlags(t *testing.T) {
	t.Parallel()
	input, feed, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = input.Close() })
	if _, err := io.WriteString(feed, "url\n"); err != nil {
		t.Fatal(err)
	}
	_ = feed.Close()
	output, err := os.CreateTemp(t.TempDir(), "output")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = output.Close() })
	fd, err := batchFD(input)
	if err != nil {
		t.Fatal(err)
	}
	before, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = streamBatch(context.Background(), input, output, int(^uint(0)>>1), false,
		func(context.Context, string) (*defuddle.Result, error) {
			return &defuddle.Result{Metadata: defuddle.Metadata{Title: "done"}}, nil
		})
	if err != nil {
		t.Fatal(err)
	}
	after, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil || before != after {
		t.Fatalf("stdin flags changed: %d -> %d, %v", before, after, err)
	}
	if _, err := input.Stat(); err != nil {
		t.Fatalf("stdin closed: %v", err)
	}
	if _, err := output.WriteString("still open"); err != nil {
		t.Fatalf("stdout closed: %v", err)
	}
}
