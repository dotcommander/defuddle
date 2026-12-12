//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestAuditOutputLockContention(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	locked, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = locked.Close() })
	if err := lockOutput(locked); err != nil {
		t.Fatal(err)
	}
	if err := replaceOutput(path, strings.NewReader("new")); err == nil {
		t.Fatal("expected lock contention")
	}
	if err := unlockOutput(locked); err != nil {
		t.Fatal(err)
	}
	if err := locked.Close(); err != nil {
		t.Fatal(err)
	}
	if err := replaceOutput(path, iotest.ErrReader(io.ErrUnexpectedEOF)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected copy error: %v", err)
	}
	if err := replaceOutput(path, strings.NewReader("new")); err != nil {
		t.Fatal(err)
	}
}
