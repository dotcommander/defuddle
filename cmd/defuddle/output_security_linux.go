//go:build linux

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// preserveOutputSecurity must finish successfully before dst is published. Every
// operation uses the already-open files, including when src is write-only.
func preserveOutputSecurity(src, dst *os.File) error {
	var original, staged unix.Stat_t
	if err := unix.Fstat(int(src.Fd()), &original); err != nil {
		return fmt.Errorf("inspect output ownership: %w", err)
	}
	if err := unix.Fstat(int(dst.Fd()), &staged); err != nil {
		return fmt.Errorf("inspect staged ownership: %w", err)
	}
	if original.Mode&unix.S_IFMT != unix.S_IFREG || staged.Mode&unix.S_IFMT != unix.S_IFREG {
		return fmt.Errorf("output security requires regular files")
	}
	attrs, err := linuxOutputXattrs(int(src.Fd()))
	if err != nil {
		return fmt.Errorf("read output security attributes: %w", err)
	}
	// These signatures authenticate the old bytes. Copying them would not
	// preserve their meaning, and silently discarding them would weaken policy.
	for _, name := range []string{"security.ima", "security.evm"} {
		if _, ok := attrs[name]; ok {
			return fmt.Errorf("cannot preserve content-bound output attribute %s", name)
		}
	}
	// Changed content must not inherit executable privilege from the old file.
	delete(attrs, "security.capability")
	if original.Uid != staged.Uid || original.Gid != staged.Gid {
		if err := unix.Fchown(int(dst.Fd()), int(original.Uid), int(original.Gid)); err != nil {
			return fmt.Errorf("preserve output ownership: %w", err)
		}
	}
	mode := original.Mode & (0o777 | unix.S_ISVTX)
	// Copy other security attributes before an ACL or mode can grant access.
	acl, hasACL := attrs["system.posix_acl_access"]
	delete(attrs, "system.posix_acl_access")
	if err := linuxReplaceOutputXattrs(int(dst.Fd()), attrs); err != nil {
		return err
	}
	if hasACL {
		if err := unix.Fsetxattr(int(dst.Fd()), "system.posix_acl_access", acl, 0); err != nil {
			return fmt.Errorf("preserve output ACL: %w", err)
		}
	}
	if err := unix.Fchmod(int(dst.Fd()), mode); err != nil {
		return fmt.Errorf("preserve output permissions: %w", err)
	}
	if hasACL {
		actual, err := linuxOutputXattrs(int(dst.Fd()))
		if err != nil {
			return fmt.Errorf("verify output ACL: %w", err)
		}
		if !bytes.Equal(actual["system.posix_acl_access"], acl) {
			return fmt.Errorf("staged output ACL differs")
		}
	}
	if err := unix.Fstat(int(dst.Fd()), &staged); err != nil {
		return fmt.Errorf("verify output ownership: %w", err)
	}
	if staged.Uid != original.Uid || staged.Gid != original.Gid || staged.Mode&0o7777 != mode {
		return fmt.Errorf("staged output ownership or permissions differ")
	}
	return nil
}

func linuxReplaceOutputXattrs(fd int, expected map[string][]byte) error {
	current, err := linuxOutputXattrs(fd)
	if err != nil {
		return fmt.Errorf("read staged security attributes: %w", err)
	}
	for name := range current {
		if _, keep := expected[name]; !keep {
			if err := unix.Fremovexattr(fd, name); err != nil {
				return fmt.Errorf("remove staged attribute %s: %w", name, err)
			}
		}
	}
	for name, value := range expected {
		if existing, ok := current[name]; ok && bytes.Equal(existing, value) {
			continue
		}
		if err := unix.Fsetxattr(fd, name, value, 0); err != nil {
			return fmt.Errorf("preserve output attribute %s: %w", name, err)
		}
	}
	actual, err := linuxOutputXattrs(fd)
	if err != nil {
		return fmt.Errorf("verify output security attributes: %w", err)
	}
	if len(actual) != len(expected) {
		return fmt.Errorf("staged output security attributes differ")
	}
	for name, value := range expected {
		if got, ok := actual[name]; !ok || !bytes.Equal(got, value) {
			return fmt.Errorf("staged output attribute %s differs", name)
		}
	}
	return nil
}

func linuxOutputXattrs(fd int) (map[string][]byte, error) {
	// Linux bounds a complete xattr name list to 64 KiB. A single syscall
	// avoids a size-query race and ERANGE fails closed if that bound changes.
	list := make([]byte, 64*1024)
	n, err := unix.Flistxattr(fd, list)
	if err != nil {
		if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EOPNOTSUPP) {
			return map[string][]byte{}, nil
		}
		return nil, err
	}
	attrs := make(map[string][]byte)
	for _, name := range strings.Split(string(list[:n]), "\x00") {
		if name == "" {
			continue
		}
		size, err := unix.Fgetxattr(fd, name, nil)
		if err != nil {
			return nil, fmt.Errorf("size attribute %s: %w", name, err)
		}
		value := make([]byte, max(size, 1))
		n, err := unix.Fgetxattr(fd, name, value)
		if err != nil {
			return nil, fmt.Errorf("read attribute %s: %w", name, err)
		}
		attrs[name] = value[:n]
	}
	return attrs, nil
}
