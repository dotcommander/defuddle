//go:build unix

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

func openBatchFIFO(ctx context.Context, path string) (io.ReadCloser, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// An absolute executable bypasses PATH; an absolute operand cannot be
	// interpreted as an option. cat supplies POSIX FIFO open/EOF semantics.
	command := exec.CommandContext(ctx, "/bin/cat", absolute) // #nosec G204 -- fixed executable and absolute path operand.
	reader := &batchFIFOReader{command: command}
	command.Stderr = &reader.stderr
	pipe, err := command.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("creating FIFO reader: %w", err)
	}
	reader.pipe = pipe
	if err := command.Start(); err != nil {
		_ = pipe.Close()
		return nil, fmt.Errorf("starting FIFO reader: %w", err)
	}
	return reader, nil
}

type batchFIFOReader struct {
	command   *exec.Cmd
	pipe      io.ReadCloser
	stderr    bytes.Buffer
	waitOnce  sync.Once
	closeOnce sync.Once
	waitErr   error
	closeErr  error
}

func (r *batchFIFOReader) wait() error {
	r.waitOnce.Do(func() {
		r.waitErr = r.command.Wait()
		if r.waitErr != nil {
			r.waitErr = fmt.Errorf("FIFO reader: %w: %s", r.waitErr, strings.TrimSpace(r.stderr.String()))
		}
	})
	return r.waitErr
}

func (r *batchFIFOReader) Read(p []byte) (int, error) {
	n, err := r.pipe.Read(p)
	if errors.Is(err, io.EOF) {
		if childErr := r.wait(); childErr != nil {
			return n, childErr
		}
	}
	return n, err
}

func (r *batchFIFOReader) Close() error {
	r.closeOnce.Do(func() {
		pipeErr := r.pipe.Close()
		if errors.Is(pipeErr, os.ErrClosed) {
			pipeErr = nil
		}
		killErr := r.command.Process.Kill()
		if errors.Is(killErr, os.ErrProcessDone) {
			killErr = nil
		}
		// Wait joins the child and its stderr copier on every exit path,
		// including cancellation while the child is still opening the FIFO.
		r.closeErr = errors.Join(pipeErr, killErr, r.wait())
	})
	return r.closeErr
}
