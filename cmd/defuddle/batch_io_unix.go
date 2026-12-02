//go:build unix

package main

import (
	"context"
	"errors"
	"io"
	"math"
	"os"
	"runtime"
	"time"

	"golang.org/x/sys/unix"
)

// Named FIFOs need a blocking open handshake to distinguish an empty writer
// from no writer. A disposable child performs that handshake, so cancellation
// never leaves the command blocked in an uninterruptible in-process open.
func openBatchInput(ctx context.Context, path string) (io.ReadCloser, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeNamedPipe != 0 {
		return openBatchFIFO(ctx, path)
	}
	// Keep a replacement of the inspected pathname by a FIFO from turning
	// the in-process open into an uninterruptible wait.
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path)
	opened, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if opened.Mode()&os.ModeNamedPipe != 0 {
		_ = file.Close()
		return openBatchFIFO(ctx, path)
	}
	return file, nil
}

type batchFileReader struct {
	ctx      context.Context
	file     *os.File
	seenData bool
}

func (r *batchFileReader) Read(p []byte) (int, error) {
	defer runtime.KeepAlive(r.file)
	if len(p) == 0 {
		return 0, nil
	}
	fd, err := batchFD(r.file)
	if err != nil {
		return 0, err
	}
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil {
		return 0, err
	}
	for {
		if err := r.ctx.Err(); err != nil {
			return 0, err
		}
		// Darwin can omit POLLHUP after draining a FIFO. Once its first
		// writer supplied data, a nonblocking read distinguishes EOF (0)
		// from an idle live writer (EAGAIN), without waiting for another event.
		if !r.seenData || flags&unix.O_NONBLOCK == 0 {
			if err := waitBatchFD(r.ctx, fd, unix.POLLIN, false); err != nil {
				return 0, err
			}
		}
		n, err := unix.Read(fd, p)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if errors.Is(err, unix.EAGAIN) {
			if err := waitBatchFD(r.ctx, fd, unix.POLLIN, r.seenData && flags&unix.O_NONBLOCK != 0); err != nil {
				return 0, err
			}
			continue
		}
		if n > 0 {
			r.seenData = true
		}
		if n == 0 && err == nil {
			return 0, io.EOF
		}
		return n, err
	}
}

type batchFileWriter struct {
	ctx  context.Context
	file *os.File
}

func (w batchFileWriter) Write(p []byte) (int, error) {
	defer runtime.KeepAlive(w.file)
	fd, err := batchFD(w.file)
	if err != nil {
		return 0, err
	}
	written := 0
	for len(p) != 0 {
		if err := waitBatchFD(w.ctx, fd, unix.POLLOUT, false); err != nil {
			return written, err
		}
		// POSIX guarantees PIPE_BUF >= 512. Keeping each pipe write within
		// that size means writable readiness cannot lead to a large blocking
		// write, even for inherited descriptors outside Go's runtime poller.
		size := min(len(p), 512)
		n, err := unix.Write(fd, p[:size])
		if errors.Is(err, unix.EINTR) || errors.Is(err, unix.EAGAIN) {
			continue
		}
		if n > 0 {
			written += n
			p = p[n:]
		}
		if err != nil {
			return written, err
		}
		if n == 0 {
			return written, io.ErrShortWrite
		}
	}
	return written, nil
}

// Polling keeps inherited blocking files cancellable without changing their
// flags, deadlines, or ownership. Only the batch command consumes these streams.
func waitBatchFD(ctx context.Context, fd int, events int16, probeEOF bool) error {
	if fd < 0 || fd > math.MaxInt32 {
		return unix.EBADF
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		wait := 20 * time.Millisecond
		if deadline, ok := ctx.Deadline(); ok {
			wait = min(wait, time.Until(deadline))
		}
		milliseconds := max(1, int((wait+time.Millisecond-1)/time.Millisecond))
		fds := []unix.PollFd{{Fd: int32(fd), Events: events}}
		n, err := unix.Poll(fds, milliseconds)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// Darwin may omit POLLHUP after a FIFO is drained. A nonblocking
		// read probe observes EOF without confusing idle live writers.
		if n == 0 && probeEOF {
			return nil
		}
		if n > 0 {
			if fds[0].Revents&unix.POLLNVAL != 0 {
				return os.ErrClosed
			}
			// HUP and ERR must reach read/write to report EOF or EPIPE.
			if fds[0].Revents&(events|unix.POLLHUP|unix.POLLERR) != 0 {
				return nil
			}
		}
	}
}

// Unlike File.Fd, SyscallConn does not switch a pollable descriptor back to
// blocking mode. The stream owner keeps the file open for the whole batch.
func batchFD(file *os.File) (int, error) {
	raw, err := file.SyscallConn()
	if err != nil {
		return 0, err
	}
	fd := -1
	err = raw.Control(func(value uintptr) { fd = int(value) })
	return fd, err
}
