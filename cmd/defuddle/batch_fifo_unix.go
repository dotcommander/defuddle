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
	"sync"
)

const batchFIFOHelperEnv = "DEFUDDLE_INTERNAL_FIFO_HELPER"
const batchFIFOHelperArg = "--defuddle-internal-fifo-reader"

// The helper watches an inherited pipe so it exits even if its parent is killed
// while its FIFO open is blocked. It must start before the test or CLI entrypoint.
func init() {
	if os.Getenv(batchFIFOHelperEnv) != "1" || len(os.Args) != 3 || os.Args[1] != batchFIFOHelperArg {
		return
	}
	parent := os.NewFile(3, "parent-liveness")
	go func() {
		_, _ = io.Copy(io.Discard, parent)
		os.Exit(1)
	}()
	input, err := os.Open(os.Args[2]) //nolint:gosec // The parent passes the selected input FIFO.
	if err == nil {
		_, err = io.Copy(os.Stdout, input)
		_ = input.Close()
	}
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func openBatchFIFO(ctx context.Context, path string) (io.ReadCloser, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	parentRead, parentWrite, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, executable, batchFIFOHelperArg, path) //nolint:gosec // Re-execute this binary as the FIFO helper.
	command.Env = append(os.Environ(), batchFIFOHelperEnv+"=1")
	command.ExtraFiles = []*os.File{parentRead}
	reader := &batchFIFOReader{command: command, liveness: parentWrite}
	command.Stderr = &reader.stderr
	pipe, err := command.StdoutPipe()
	if err != nil {
		_ = parentRead.Close()
		_ = parentWrite.Close()
		return nil, fmt.Errorf("creating FIFO reader: %w", err)
	}
	reader.pipe = pipe
	err = command.Start()
	_ = parentRead.Close()
	if err != nil {
		_ = pipe.Close()
		_ = parentWrite.Close()
		return nil, fmt.Errorf("starting FIFO reader: %w", err)
	}
	return reader, nil
}

type batchFIFOReader struct {
	command   *exec.Cmd
	pipe      io.ReadCloser
	liveness  *os.File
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
			r.waitErr = fmt.Errorf("FIFO reader: %w: %s", r.waitErr, r.stderr.String())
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
		_ = r.liveness.Close()
		pipeErr := r.pipe.Close()
		if errors.Is(pipeErr, os.ErrClosed) {
			pipeErr = nil
		}
		killErr := r.command.Process.Kill()
		if errors.Is(killErr, os.ErrProcessDone) {
			killErr = nil
		}
		r.closeErr = errors.Join(pipeErr, killErr, r.wait())
	})
	return r.closeErr
}
