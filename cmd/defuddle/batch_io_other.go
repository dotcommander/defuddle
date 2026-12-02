//go:build !unix && !windows

package main

import (
	"context"
	"fmt"
	"io"
	"os"
)

func openBatchInput(ctx context.Context, path string) (io.ReadCloser, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("batch input pathname cannot be opened cancellably on this platform: %s", path)
	}
	return os.Open(path)
}

type batchFileReader struct {
	ctx  context.Context
	file *os.File
}

func (r batchFileReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	// Native pollable pipes support deadlines. Regular files can reject them,
	// and retain their ordinary synchronous read behavior on this fallback.
	restore, err := batchDeadline(r.ctx, r.file.SetReadDeadline)
	if err != nil {
		return 0, fmt.Errorf("batch input cannot be canceled on this platform: %w", err)
	}
	defer restore()
	n, err := r.file.Read(p)
	if r.ctx.Err() != nil {
		return n, r.ctx.Err()
	}
	return n, err
}

type batchFileWriter struct {
	ctx  context.Context
	file *os.File
}

func (w batchFileWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	restore, err := batchDeadline(w.ctx, w.file.SetWriteDeadline)
	if err != nil {
		return 0, fmt.Errorf("batch output cannot be canceled on this platform: %w", err)
	}
	defer restore()
	n, err := w.file.Write(p)
	if w.ctx.Err() != nil {
		return n, w.ctx.Err()
	}
	return n, err
}
