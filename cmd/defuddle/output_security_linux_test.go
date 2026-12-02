//go:build linux

package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func linuxSecurityFiles(t *testing.T) (*os.File, *os.File) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "existing")
	if err := os.WriteFile(path, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	src, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = src.Close() })
	dst, err := os.CreateTemp(filepath.Dir(path), "staged-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dst.Close() })
	return src, dst
}

func linuxSetTestXattr(t *testing.T, file *os.File, name string, value []byte) {
	t.Helper()
	if err := unix.Fsetxattr(int(file.Fd()), name, value, 0); err != nil {
		if errors.Is(err, unix.ENOTSUP) {
			t.Skipf("test filesystem has no extended attributes: %v", err)
		}
		t.Fatal(err)
	}
}

// A named user denied all access and a read-only owning group, with mask 044.
func linuxRestrictedTestACL(uid uint32) []byte {
	var acl bytes.Buffer
	_ = binary.Write(&acl, binary.LittleEndian, uint32(2))
	for _, entry := range []struct {
		tag, perm uint16
		id        uint32
	}{
		{1, 6, 0xffffffff}, {2, 0, uid}, {4, 4, 0xffffffff},
		{16, 4, 0xffffffff}, {32, 0, 0xffffffff},
	} {
		_ = binary.Write(&acl, binary.LittleEndian, entry)
	}
	return acl.Bytes()
}

func TestLinuxOutputSecurityPreservesACLAndAttributes(t *testing.T) {
	src, dst := linuxSecurityFiles(t)
	acl := linuxRestrictedTestACL(uint32(os.Getuid()) + 1)
	linuxSetTestXattr(t, src, "system.posix_acl_access", acl)
	linuxSetTestXattr(t, src, "user.output-policy", []byte("restricted"))
	linuxSetTestXattr(t, dst, "user.staged-only", []byte("remove"))
	if err := preserveOutputSecurity(src, dst); err != nil {
		t.Fatal(err)
	}
	attrs, err := linuxOutputXattrs(int(dst.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(attrs["system.posix_acl_access"], acl) || string(attrs["user.output-policy"]) != "restricted" {
		t.Fatalf("ACL or security attribute not preserved: %v", attrs)
	}
	if _, ok := attrs["user.staged-only"]; ok {
		t.Fatal("staged attribute survived")
	}
	var original, staged unix.Stat_t
	if err := unix.Fstat(int(src.Fd()), &original); err != nil {
		t.Fatal(err)
	}
	if err := unix.Fstat(int(dst.Fd()), &staged); err != nil {
		t.Fatal(err)
	}
	if staged.Uid != original.Uid || staged.Gid != original.Gid || staged.Mode&0o777 != 0o640 {
		t.Fatalf("owner/group/permissions changed: %+v", staged)
	}
}

func TestLinuxOutputSecurityRemovesInheritedACL(t *testing.T) {
	src, dst := linuxSecurityFiles(t)
	linuxSetTestXattr(t, dst, "system.posix_acl_access", linuxRestrictedTestACL(uint32(os.Getuid())+1))
	if err := preserveOutputSecurity(src, dst); err != nil {
		t.Fatal(err)
	}
	attrs, err := linuxOutputXattrs(int(dst.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := attrs["system.posix_acl_access"]; ok {
		t.Fatal("inherited staged ACL survived without a source ACL")
	}
}

func TestLinuxOutputSecurityDropsSetIDBits(t *testing.T) {
	src, dst := linuxSecurityFiles(t)
	if err := unix.Fchmod(int(src.Fd()), 0o6750); err != nil {
		t.Fatal(err)
	}
	if err := preserveOutputSecurity(src, dst); err != nil {
		t.Fatal(err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(int(dst.Fd()), &stat); err != nil {
		t.Fatal(err)
	}
	if stat.Mode&0o7777 != 0o750 {
		t.Fatalf("replacement retained privilege bits: %o", stat.Mode)
	}
}

func TestLinuxOutputSecurityFailsForClosedDescriptor(t *testing.T) {
	src, dst := linuxSecurityFiles(t)
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	if err := preserveOutputSecurity(src, dst); err == nil {
		t.Fatal("unpreservable security metadata succeeded")
	}
	data, err := os.ReadFile(src.Name())
	if err != nil || string(data) != "old" {
		t.Fatalf("existing output changed: %q, %v", data, err)
	}
}

func TestLinuxOutputSecurityPreservesDifferentGroup(t *testing.T) {
	src, dst := linuxSecurityFiles(t)
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	gid := -1
	for _, candidate := range groups {
		if candidate != os.Getgid() {
			gid = candidate
			break
		}
	}
	if os.Geteuid() == 0 {
		gid = 65534
	}
	if gid < 0 {
		t.Skip("requires root or supplementary group membership")
	}
	if err := unix.Fchown(int(src.Fd()), os.Getuid(), gid); err != nil {
		t.Fatal(err)
	}
	if err := preserveOutputSecurity(src, dst); err != nil {
		t.Fatal(err)
	}
	var stat unix.Stat_t
	if err := unix.Fstat(int(dst.Fd()), &stat); err != nil {
		t.Fatal(err)
	}
	if stat.Gid != uint32(gid) {
		t.Fatalf("group changed: got %d, want %d", stat.Gid, gid)
	}
}

func TestLinuxOutputSecurityDropsFileCapabilities(t *testing.T) {
	src, dst := linuxSecurityFiles(t)
	// VFS_CAP_REVISION_2 | VFS_CAP_FLAGS_EFFECTIVE, CAP_NET_BIND_SERVICE.
	capability := make([]byte, 20)
	binary.LittleEndian.PutUint32(capability, 0x02000001)
	binary.LittleEndian.PutUint32(capability[4:], 1<<10)
	if err := unix.Fsetxattr(int(src.Fd()), "security.capability", capability, 0); err != nil {
		if errors.Is(err, unix.EPERM) || errors.Is(err, unix.ENOTSUP) {
			t.Skipf("cannot create capability fixture: %v", err)
		}
		t.Fatal(err)
	}
	if err := preserveOutputSecurity(src, dst); err != nil {
		t.Fatal(err)
	}
	attrs, err := linuxOutputXattrs(int(dst.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := attrs["security.capability"]; ok {
		t.Fatal("changed content retained file capabilities")
	}
}

func TestLinuxOutputSecurityFailsIfAttributeCannotBeSet(t *testing.T) {
	_, dst := linuxSecurityFiles(t)
	if err := linuxReplaceOutputXattrs(int(dst.Fd()), map[string][]byte{"invalid-namespace": []byte("policy")}); err == nil {
		t.Fatal("unsupported security attribute silently discarded")
	}
}
