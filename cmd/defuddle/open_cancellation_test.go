package main

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestAuditOpenCancellationClosesLateHandle(t *testing.T) {
	t.Parallel()
	file, err := os.CreateTemp(t.TempDir(), "late")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started, resume := make(chan struct{}), make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := openWithCancellation(ctx, func() (*os.File, error) {
			close(started)
			<-resume
			return file, nil
		}, func(ctx context.Context, operation func() (int, error)) (int, error) {
			n, err := operation()
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			return n, err
		})
		result <- err
	}()
	<-started
	cancel()
	close(resume)
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if _, err := file.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("late handle not closed: %v", err)
	}
}
