//go:build unix

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dotcommander/defuddle"
	"golang.org/x/sys/unix"
)

var errPublishedBeforeSealing = errors.New("published before sealing")

func TestAuditOutputPolicyAtRename(t *testing.T) {
	t.Parallel()
	if !sealedOutputSupported {
		t.Skip("sealed publication is not supported on this platform")
	}
	path := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	err := replaceOutputWithRename(t.Context(), path, strings.NewReader("new"), (*os.File).Sync, func(from, to string) error {
		if err := os.Chmod(path, 0600); err != nil {
			return err
		}
		if err := os.Rename(from, to); err != nil {
			return err
		}
		info, err := os.Stat(to)
		if err != nil {
			return err
		}
		if info.Mode().Perm() != 0 {
			return fmt.Errorf("%w: %o", errPublishedBeforeSealing, info.Mode().Perm())
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "new" {
		t.Fatalf("content %q: %v", data, err)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("staging cleanup: %v, %v", entries, err)
	}
}

func TestAuditOutputPolicyDuringSync(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "out")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	err := replaceOutputWithSync(path, strings.NewReader("new"), func(f *os.File) error {
		if err := os.Chmod(path, 0600); err != nil {
			return err
		}
		return f.Sync()
	})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("mode %o", info.Mode().Perm())
	}
}

func TestAuditFIFOHelperParentLiveness(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "fifo")
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	reader, err := openBatchFIFO(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	child := reader.(*batchFIFOReader)
	if err := child.liveness.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- child.wait() }()
	select {
	case <-done: //nolint:errcheck // The helper is expected to exit with an error.
	case <-time.After(3 * time.Second):
		_ = child.command.Process.Kill()
		t.Fatal("helper survived parent pipe EOF")
	}
	_ = child.Close()
}

type auditSignaledReader struct {
	*os.File
	started chan struct{}
}

func (r auditSignaledReader) Read(p []byte) (int, error) {
	close(r.started)
	return r.File.Read(p)
}

func TestAuditParseBlockedStdinCancellation(t *testing.T) {
	t.Parallel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	deps, _, _ := testDeps()
	started := make(chan struct{})
	deps.Stdin = auditSignaledReader{File: r, started: started}
	done := make(chan error, 1)
	go func() { done <- (&ParseOptions{Source: "-"}).runWithDeps(ctx, deps) }()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("%v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("parse did not cancel")
	}
}

func TestAuditBlockedOutputCancellation(t *testing.T) {
	t.Parallel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	err = writeOutputContext(ctx, "", strings.Repeat("x", 1024*1024), w, io.Discard)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
}

func TestAuditFIFOOutputOpenCancellation(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "fifo")
	if err := unix.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	err := writeOutputContext(ctx, path, "content", io.Discard, io.Discard)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
}

func TestAuditMarkdownUnavailable(t *testing.T) {
	t.Parallel()
	for _, opts := range []*ParseOptions{{Markdown: true}, {Property: "contentMarkdown"}} {
		if _, err := renderOutput(&defuddle.Result{Content: "<p>html</p>"}, opts); err == nil {
			t.Fatal("expected error")
		}
	}
}

func TestAuditBatchURLRedaction(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	secret := "https://user:secret@example.com/a?token=private"
	err := encodeBatchResult(json.NewEncoder(&out), defuddle.URLResult{URL: secret, Err: fmt.Errorf("%w: %s", errPublishedBeforeSealing, secret)}, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "secret") || strings.Contains(out.String(), "private") {
		t.Fatal(out.String())
	}
}
