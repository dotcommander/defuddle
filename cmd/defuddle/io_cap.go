// Package main: bounded I/O helpers for parse mode.
//
// All local input paths (stdin, --output file, HTML files) share a single
// size ceiling (maxInputSize) and a directory-traversal guard so a pathological
// input cannot OOM the process or escape its working set.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dotcommander/defuddle"
)

// maxInputSize bounds local input reads (stdin and HTML files) for parse mode.
// Matches the library's URL fetch cap (defuddle.maxResponseSize = 5 MiB) so all
// input paths share one ceiling. URL parsing is unaffected — the library enforces
// its own cap internally.
const maxInputSize = 5 * 1024 * 1024

// readCapped reads from r up to maxInputSize bytes. If r yields more, it returns
// defuddle.ErrTooLarge so callers can branch with errors.Is. The source argument
// is included in the wrapped error for diagnostics ("stdin" or a file path).
func readCapped(r io.Reader, source string) ([]byte, error) {
	// Read one extra byte to detect overflow without an extra Read call.
	buf, err := io.ReadAll(io.LimitReader(r, maxInputSize+1))
	if err != nil {
		return nil, err
	}
	if len(buf) > maxInputSize {
		return nil, fmt.Errorf("read %s: input exceeds %d bytes: %w", source, maxInputSize, defuddle.ErrTooLarge)
	}
	return buf, nil
}

func readFile(filename string) (string, error) {
	if err := validateFilePath(filename); err != nil {
		return "", err
	}
	f, err := os.Open(filename) // #nosec G304 - path validated above
	if err != nil {
		return "", fmt.Errorf("error reading file: %w", err)
	}
	defer func() { _ = f.Close() }()
	content, err := readCapped(f, filename)
	if err != nil {
		return "", fmt.Errorf("error reading file: %w", err)
	}
	return string(content), nil
}

func validateFilePath(filename string) error {
	// Reject directory traversal by cleaning the path and checking for ".." components.
	// strings.Contains(filename, "..") is bypassable (e.g. "a..b" matches but is safe;
	// "%2e%2e" or unicode variants could slip through after URL decode).
	// filepath.Clean resolves all ".." sequences first, so the check is exact.
	cleaned := filepath.Clean(filename)
	for part := range strings.SplitSeq(cleaned, string(filepath.Separator)) {
		if part == ".." {
			return ErrDirectoryTraversal
		}
	}
	return nil
}

func writeOutput(filename, content string) error {
	return writeOutputTo(filename, content, os.Stdout, os.Stderr)
}

func writeOutputTo(filename, content string, stdout, stderr io.Writer) error {
	if filename == "" {
		_, err := io.WriteString(stdout, content)
		return err
	}
	if err := validateFilePath(filename); err != nil {
		return err
	}

	err := replaceOutput(filename, strings.NewReader(content))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrOutputWrite, err)
	}

	fmt.Fprintf(stderr, "Output written to %s\n", filename)
	return nil
}

var (
	errOutputSymlinkLimit         = errors.New("too many symlinks in output path")
	errOutputChangedOnOpen        = errors.New("output changed while opening")
	errOutputChangedBeforeReplace = errors.New("output changed before replacement of")
)

// Keep symlink destinations and stream sinks usable. For a regular file,
// publish only after the complete replacement has been synced and closed.
func replaceOutput(path string, content io.Reader) error {
	return replaceOutputWithSync(path, content, (*os.File).Sync)
}

func replaceOutputWithSync(path string, content io.Reader, syncFile func(*os.File) error) error {
	var original *os.File
	for links := 0; ; links++ {
		fi, err := os.Lstat(path)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			if links >= 40 {
				return fmt.Errorf("%w %q", errOutputSymlinkLimit, path)
			}
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			if !filepath.IsAbs(target) {
				dir, _ := filepath.Split(path)
				target = dir + target
			}
			path = target
			continue
		}
		// Opening without truncation preserves the destination's write-access
		// check. Devices and pipes receive bytes directly.
		dst, err := os.OpenFile(path, os.O_WRONLY, 0) // #nosec G304 -- the caller supplies the validated output path.
		if err != nil {
			return err
		}
		opened, err := dst.Stat()
		if err != nil || !os.SameFile(fi, opened) {
			_ = dst.Close()
			if err != nil {
				return err
			}
			return fmt.Errorf("%w %q", errOutputChangedOnOpen, path)
		}
		if !opened.Mode().IsRegular() {
			_, err := io.Copy(dst, content)
			return errors.Join(err, dst.Close())
		}
		original = dst
		defer func() {
			if original != nil {
				_ = original.Close()
			}
		}()
		break
	}
	dir, _ := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	tmp, err := os.CreateTemp(dir, ".defuddle-*")
	if err != nil {
		return err
	}
	// A temporary file can inherit broader permissions from its directory.
	// Install the destination policy before the first byte reaches it.
	if original != nil {
		err = preserveOutputSecurity(original, tmp)
	}
	if err == nil {
		_, err = io.Copy(tmp, content)
	}
	if err == nil && original != nil {
		// A writer may tighten access on the original during a long copy.
		// Reconcile the current policy before publishing the replacement.
		err = preserveOutputSecurity(original, tmp)
	}
	if err == nil {
		if syncErr := syncFile(tmp); syncErr != nil {
			err = fmt.Errorf("sync staged output: %w", syncErr)
		}
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	existing := original != nil
	if err == nil && existing {
		// Windows requires our destination handle to be closed before rename.
		old, statErr := original.Stat()
		current, pathErr := os.Lstat(path)
		err = errors.Join(statErr, pathErr, original.Close())
		original = nil
		if err == nil && !os.SameFile(old, current) {
			err = fmt.Errorf("%w %q", errOutputChangedBeforeReplace, path)
		}
	}
	if err == nil && existing {
		err = os.Rename(tmp.Name(), path)
	} else if err == nil {
		// A concurrent creator may already have installed its own access policy.
		// Link publishes a complete new file only when the name is still free.
		err = os.Link(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	// Once published, do not roll back on error: another writer may have
	// already changed the destination. Sync after removing the staging name.
	var cleanupErr error
	if !existing {
		cleanupErr = os.Remove(tmp.Name())
	}
	if syncErr := syncOutputDirectory(dir); syncErr != nil {
		return errors.Join(cleanupErr, fmt.Errorf("output published but directory sync failed: %w", syncErr))
	}
	return cleanupErr
}
