package main

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func outputPolicyExtras(file *os.File) (map[string][]byte, error) {
	attrs, err := linuxOutputXattrs(int(file.Fd()))
	delete(attrs, "system.posix_acl_access")
	delete(attrs, "security.capability")
	return attrs, err
}

func grantSealedOutput(source, destination *os.File) error {
	var src, dst unix.Stat_t
	if err := unix.Fstat(int(source.Fd()), &src); err != nil {
		return err
	}
	if err := unix.Fstat(int(destination.Fd()), &dst); err != nil {
		return err
	}
	attrs, err := linuxOutputXattrs(int(source.Fd()))
	if err != nil {
		return err
	}
	if src.Uid != dst.Uid || src.Gid != dst.Gid {
		if err := unix.Fchown(int(destination.Fd()), int(src.Uid), int(src.Gid)); err != nil {
			return err
		}
	}
	if acl, ok := attrs["system.posix_acl_access"]; ok {
		if err := unix.Fsetxattr(int(destination.Fd()), "system.posix_acl_access", acl, 0); err != nil {
			return err
		}
	}
	return unix.Fchmod(int(destination.Fd()), src.Mode&(0o777|unix.S_ISVTX))
}

func secureStageDirectory(path string) error { return os.Chmod(path, 0700) }

func sealOutput(file *os.File) error {
	if err := unix.Fremovexattr(int(file.Fd()), "system.posix_acl_access"); err != nil && !errors.Is(err, unix.ENODATA) && !errors.Is(err, unix.ENOTSUP) {
		return err
	}
	if err := unix.Fchmod(int(file.Fd()), 0); err != nil {
		return err
	}
	return verifySealedOutput(file)
}

func verifySealedOutput(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Mode().Perm() != 0 {
		return fmt.Errorf("output is not sealed")
	}
	return nil
}
