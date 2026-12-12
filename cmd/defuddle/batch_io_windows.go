package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"golang.org/x/sys/windows"
)

func openBatchInput(ctx context.Context, path string) (io.ReadCloser, error) {
	return openWindowsContext(ctx, path, os.O_RDONLY)
}

func openWindowsContext(ctx context.Context, path string, flag int) (*os.File, error) {
	return openWithCancellation(ctx, func() (*os.File, error) {
		return os.OpenFile(path, flag, 0)
	}, batchWindowsSynchronousIO)
}

type batchFileReader struct {
	ctx  context.Context
	file *os.File
}

func (r batchFileReader) Read(p []byte) (int, error) {
	return batchWindowsIO(r.ctx, r.file.SetReadDeadline, func() (int, error) { return r.file.Read(p) })
}

type batchFileWriter struct {
	ctx  context.Context
	file *os.File
}

func (w batchFileWriter) Write(p []byte) (int, error) {
	return batchWindowsIO(w.ctx, w.file.SetWriteDeadline, func() (int, error) { return w.file.Write(p) })
}

var batchCancelSynchronousIO = windows.NewLazySystemDLL("kernel32.dll").NewProc("CancelSynchronousIo")

// Go's poller handles overlapped pipes. Inherited synchronous pipes instead
// require cancellation of the specific thread issuing their blocking I/O.
func batchWindowsIO(ctx context.Context, setDeadline func(time.Time) error, operation func() (int, error)) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if restore, err := batchDeadline(ctx, setDeadline); err == nil {
		defer restore()
		n, err := operation()
		if ctx.Err() != nil {
			return n, ctx.Err()
		}
		return n, err
	}
	return batchWindowsSynchronousIO(ctx, operation)
}

func batchWindowsSynchronousIO(ctx context.Context, operation func() (int, error)) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := batchCancelSynchronousIO.Find(); err != nil {
		return 0, fmt.Errorf("batch stream cannot be canceled: %w", err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	thread, err := windows.OpenThread(windows.THREAD_TERMINATE, false, windows.GetCurrentThreadId())
	if err != nil {
		return 0, fmt.Errorf("opening batch I/O thread for cancellation: %w", err)
	}
	defer windows.CloseHandle(thread)
	finished := make(chan struct{})
	joined := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(joined)
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-finished:
				return
			default:
			}
			// Retry closes the race where cancellation arrives immediately
			// before the synchronous kernel operation starts.
			_, _, _ = batchCancelSynchronousIO.Call(uintptr(thread))
			select {
			case <-finished:
				return
			case <-ticker.C:
			}
		}
	})
	n, err := operation()
	close(finished)
	if !stop() {
		<-joined
	}
	// The callback is joined before this thread can issue unrelated I/O or
	// return to the runtime. The borrowed stream handle is never closed.
	if ctx.Err() != nil {
		return n, ctx.Err()
	}
	return n, err
}
