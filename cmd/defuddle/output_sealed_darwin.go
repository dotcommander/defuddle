package main

import (
	"encoding/binary"
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

var errOutputNotSealed = errors.New("output is not sealed")

func outputPolicyExtras(file *os.File) (map[string][]byte, error) {
	result := make(map[string][]byte)
	for _, name := range []string{"com.apple.quarantine", "com.apple.macl", "com.apple.rootless"} {
		value, exists, err := darwinReadPolicyXattr(int(file.Fd()), name)
		if err != nil {
			return nil, err
		}
		if exists {
			result[name] = value
		}
	}
	return result, nil
}

func grantSealedOutput(source, destination *os.File) error {
	return preserveDarwinSecurity(source, destination, false)
}

func secureStageDirectory(path string) error {
	dir, err := os.Open(path) //nolint:gosec // The stage directory is created by the caller.
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	if err := removeOutputACL(dir); err != nil {
		return err
	}
	return dir.Chmod(0700)
}

func removeOutputACL(file *os.File) error {
	return darwinAttrCall(unix.SYS_FSETATTRLIST, int(file.Fd()), unix.ATTR_CMN_EXTENDED_SECURITY, darwinRemoveACL(), 0) //nolint:staticcheck // Existing Darwin attribute syscall adapter.
}

func sealOutput(file *os.File) error {
	if err := removeOutputACL(file); err != nil {
		return err
	}
	if err := file.Chmod(0); err != nil {
		return err
	}
	return verifySealedOutput(file)
}

func verifySealedOutput(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	acl, err := darwinGetAttrs(int(file.Fd()), unix.ATTR_CMN_EXTENDED_SECURITY)
	if err != nil {
		return err
	}
	if info.Mode().Perm() != 0 || len(acl) < 8 || binary.NativeEndian.Uint32(acl[4:8]) != 0 {
		return errOutputNotSealed
	}
	return nil
}
