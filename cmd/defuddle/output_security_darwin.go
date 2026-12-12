package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/unix"
)

var (
	errDarwinOutputFlags       = errors.New("cannot preserve differing output file flags")
	errDarwinOutputPolicy      = errors.New("staged output ownership, permissions or ACL differ")
	errDarwinOutputXattrSize   = errors.New("policy attribute is too large to verify")
	errDarwinOutputXattrPolicy = errors.New("staged attribute differs")
	errDarwinOutputACLSize     = errors.New("invalid security attribute buffer length")
)

// Read and apply security metadata on open file descriptors. An ACL can grant
// read access even when the file's POSIX mode is 0600.
func preserveOutputSecurity(src, dst *os.File) error {
	return preserveDarwinSecurity(src, dst, true)
}

func preserveDarwinSecurity(src, dst *os.File, copyXattrs bool) error {
	defer runtime.KeepAlive(src)
	defer runtime.KeepAlive(dst)
	from, to := int(src.Fd()), int(dst.Fd())
	var old, staged unix.Stat_t
	if err := unix.Fstat(from, &old); err != nil {
		return err
	}
	if err := unix.Fstat(to, &staged); err != nil {
		return err
	}
	if old.Uid != staged.Uid || old.Gid != staged.Gid {
		if err := unix.Fchown(to, int(old.Uid), int(old.Gid)); err != nil {
			return fmt.Errorf("preserve output owner and group: %w", err)
		}
	}
	mode := old.Mode & 01777 // A replacement must not acquire set-id privileges.
	// File flags can impose restrictions beyond the ACL. Refuse to discard
	// differing flags, except for flags describing storage or Finder tracking.
	if (old.Flags^staged.Flags)&^uint32(unix.UF_COMPRESSED|unix.UF_TRACKED) != 0 {
		return errDarwinOutputFlags
	}

	// Apply independent restrictions before the ACL or mode grants access.
	if copyXattrs {
		for _, name := range []string{"com.apple.quarantine", "com.apple.macl", "com.apple.rootless"} {
			if err := darwinPreservePolicyXattr(from, to, name); err != nil {
				return fmt.Errorf("preserve %s: %w", name, err)
			}
		}
	}

	const security = unix.ATTR_CMN_EXTENDED_SECURITY
	acl, err := darwinGetAttrs(from, security)
	if err != nil {
		return fmt.Errorf("read output ACL: %w", err)
	}
	current, err := darwinGetAttrs(to, security)
	if err != nil {
		return fmt.Errorf("read staged ACL: %w", err)
	}
	if !bytes.Equal(acl, current) {
		// The kernel's get buffer, after its length prefix, is a ready-to-use
		// attrreference and payload. An absent ACL needs an explicit deletion.
		value := acl
		if len(acl) >= 8 && binary.NativeEndian.Uint32(acl[4:8]) == 0 {
			value = darwinRemoveACL()
		}
		//nolint:staticcheck // x/sys has no descriptor-based setattrlist wrapper.
		if err := darwinAttrCall(unix.SYS_FSETATTRLIST, to, security, value, 0); err != nil {
			return fmt.Errorf("set staged ACL: %w", err)
		}
	}
	if err := unix.Fchmod(to, uint32(mode)); err != nil {
		return err
	}
	// Validate both identifier representations and the complete ordered ACL.
	const policy = security | unix.ATTR_CMN_UUID | unix.ATTR_CMN_GRPUUID
	want, err := darwinGetAttrs(from, policy)
	if err != nil {
		return err
	}
	got, err := darwinGetAttrs(to, policy)
	if err != nil {
		return err
	}
	if err := unix.Fstat(to, &staged); err != nil {
		return err
	}
	if old.Uid != staged.Uid || old.Gid != staged.Gid || staged.Mode&07777 != mode || !bytes.Equal(got, want) {
		return errDarwinOutputPolicy
	}
	return nil
}

func darwinReadPolicyXattr(fd int, key string) ([]byte, bool, error) {
	size, err := unix.Fgetxattr(fd, key, nil)
	if errors.Is(err, unix.ENOATTR) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if size > 65536 {
		return nil, false, errDarwinOutputXattrSize
	}
	b := make([]byte, max(size, 1))
	n, err := unix.Fgetxattr(fd, key, b)
	if err != nil {
		return nil, false, err
	}
	return b[:n], true, nil
}

func darwinPreservePolicyXattr(from, to int, key string) error {
	want, present, err := darwinReadPolicyXattr(from, key)
	if err != nil {
		return err
	}
	got, exists, err := darwinReadPolicyXattr(to, key)
	if err != nil || (present == exists && bytes.Equal(want, got)) {
		return err
	}
	if present {
		err = unix.Fsetxattr(to, key, want, 0)
	} else {
		err = unix.Fremovexattr(to, key)
	}
	if err != nil {
		return err
	}
	got, exists, err = darwinReadPolicyXattr(to, key)
	if err == nil && (present != exists || !bytes.Equal(want, got)) {
		return errDarwinOutputXattrPolicy
	}
	return err
}

// Darwin's attrlist ABI puts the returned byte count in the first four bytes.
// 8 KiB covers the kernel maximum of 128 ACEs plus the fixed attributes.
func darwinGetAttrs(fd int, mask uint32) ([]byte, error) {
	const bufferSize = 8192
	b := make([]byte, bufferSize)
	//nolint:staticcheck // x/sys has no descriptor-based getattrlist wrapper.
	if err := darwinAttrCall(unix.SYS_FGETATTRLIST, fd, mask, b, unix.FSOPT_REPORT_FULLSIZE); err != nil {
		return nil, err
	}
	n := binary.NativeEndian.Uint32(b)
	if n < 12 || n > bufferSize {
		return nil, fmt.Errorf("%w %d", errDarwinOutputACLSize, n)
	}
	return b[4:n], nil
}

func darwinAttrCall(trap uintptr, fd int, mask uint32, data []byte, flags uintptr) error {
	attrs := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: mask}
	// #nosec G103 -- the Darwin ABI takes pointers to the attrlist and the nonempty byte buffer.
	_, _, errno := unix.Syscall6(trap, uintptr(fd), uintptr(unsafe.Pointer(&attrs)),
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), flags, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

// sys/kauth.h requires a kauth_filesec with KAUTH_FILESEC_NOACL to delete
// an inherited ACL. A zero-length attrreference is only valid on read.
func darwinRemoveACL() []byte {
	const referenceSize, filesecSize = 8, 44
	b := make([]byte, referenceSize+filesecSize)
	binary.NativeEndian.PutUint32(b, referenceSize)
	binary.NativeEndian.PutUint32(b[4:], filesecSize)
	binary.NativeEndian.PutUint32(b[8:], 0x012cc16d)  // KAUTH_FILESEC_MAGIC
	binary.NativeEndian.PutUint32(b[44:], ^uint32(0)) // fsec_acl.acl_entrycount
	return b
}
