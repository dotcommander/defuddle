package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dotcommander/defuddle"
	"golang.org/x/sys/windows"
)

func TestBatchWindowsSynchronousPipeCancellation(t *testing.T) {
	t.Parallel()
	var read, write windows.Handle
	if err := windows.CreatePipe(&read, &write, nil, 0); err != nil {
		t.Fatal(err)
	}
	input := os.NewFile(uintptr(read), "inherited-input")
	defer input.Close()
	defer windows.CloseHandle(write)
	ctx, cancel := context.WithCancel(context.Background())
	timer := time.AfterFunc(30*time.Millisecond, cancel)
	defer timer.Stop()
	defer cancel()
	err := streamBatch(ctx, input, io.Discard, 1, true,
		func(context.Context, string) (*defuddle.Result, error) { return &defuddle.Result{}, nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if _, err := input.Stat(); err != nil {
		t.Fatalf("closed inherited input: %v", err)
	}
}

func TestBatchWindowsSynchronousOutputDeadline(t *testing.T) {
	t.Parallel()
	var read, write windows.Handle
	if err := windows.CreatePipe(&read, &write, nil, 0); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(read)
	output := os.NewFile(uintptr(write), "inherited-output")
	defer output.Close()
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
		t.Fatalf("closed inherited output: %v", err)
	}
}
