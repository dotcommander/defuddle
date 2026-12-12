package main

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

var outputReOpenFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReOpenFile")

// preserveOutputSecurity copies the complete Windows security descriptor before
// the staged file receives content. In particular, copying only the DACL would
// miss mandatory integrity labels and other access policy stored in the SACL.
// This requires the caller to already have the necessary security privileges;
// unavailable privileges or unsupported security information fail closed.
func preserveOutputSecurity(src, dst *os.File) error {
	if err := preserveWindowsOutputSecurity(src, dst); err != nil {
		return fmt.Errorf("cannot preserve complete Windows output security; destination left unchanged: %w", err)
	}
	return nil
}

func preserveWindowsOutputSecurity(src, dst *os.File) error {
	source, err := reopenOutputSecurity(src, windows.READ_CONTROL|windows.ACCESS_SYSTEM_SECURITY)
	if err != nil {
		return fmt.Errorf("open source security handle (security privilege required): %w", err)
	}
	defer windows.CloseHandle(source)
	staged, err := reopenOutputSecurity(dst, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER|windows.ACCESS_SYSTEM_SECURITY)
	if err != nil {
		return fmt.Errorf("open staged security handle (security and restore rights required): %w", err)
	}
	defer windows.CloseHandle(staged)
	return copyWindowsOutputSecurity(source, staged)
}

func copyWindowsOutputSecurity(source, staged windows.Handle) error {
	descriptor, err := windows.GetSecurityInfo(source, windows.SE_FILE_OBJECT, windows.BACKUP_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read complete source security descriptor: %w", err)
	}
	if !descriptor.IsValid() {
		return fmt.Errorf("invalid source security descriptor")
	}
	// Many replacements already inherit the exact source policy. This also
	// preserves a genuinely absent ACL without converting it to a null ACL.
	initial, err := windows.GetSecurityInfo(staged, windows.SE_FILE_OBJECT, windows.BACKUP_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read initial staged security descriptor: %w", err)
	}
	if initial.IsValid() && bytes.Equal(outputSecurityDescriptorBytes(descriptor), outputSecurityDescriptorBytes(initial)) {
		return nil
	}
	control, _, err := descriptor.Control()
	if err != nil {
		return err
	}
	// SetSecurityInfo cannot represent an absent ACL separately from a null
	// ACL. Do not turn an unrepresentable policy into a different policy.
	if control&windows.SE_DACL_PRESENT == 0 || control&windows.SE_SACL_PRESENT == 0 {
		return fmt.Errorf("source security descriptor has an absent ACL that cannot be copied exactly")
	}
	owner, _, err := descriptor.Owner()
	if err != nil {
		return err
	}
	group, _, err := descriptor.Group()
	if err != nil {
		return err
	}
	dacl, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	sacl, _, err := descriptor.SACL()
	if err != nil {
		return err
	}
	if owner == nil || group == nil {
		return fmt.Errorf("source security descriptor has no owner or group")
	}
	const information = windows.BACKUP_SECURITY_INFORMATION |
		windows.OWNER_SECURITY_INFORMATION | windows.GROUP_SECURITY_INFORMATION |
		windows.DACL_SECURITY_INFORMATION | windows.SACL_SECURITY_INFORMATION
	// First replace both ACLs under inheritance protection, so broader ACLs
	// inherited when CreateTemp created the empty file cannot survive the copy.
	err = windows.SetSecurityInfo(staged, windows.SE_FILE_OBJECT,
		information|windows.PROTECTED_DACL_SECURITY_INFORMATION|windows.PROTECTED_SACL_SECURITY_INFORMATION,
		owner, group, dacl, sacl)
	if err != nil {
		return fmt.Errorf("apply complete security descriptor: %w", err)
	}
	inheritance := windows.SECURITY_INFORMATION(0)
	if control&windows.SE_DACL_PROTECTED == 0 {
		inheritance |= windows.DACL_SECURITY_INFORMATION | windows.UNPROTECTED_DACL_SECURITY_INFORMATION
	}
	if control&windows.SE_SACL_PROTECTED == 0 {
		inheritance |= windows.SACL_SECURITY_INFORMATION | windows.UNPROTECTED_SACL_SECURITY_INFORMATION
	}
	if inheritance != 0 {
		if err := windows.SetSecurityInfo(staged, windows.SE_FILE_OBJECT, inheritance, nil, nil, dacl, sacl); err != nil {
			return fmt.Errorf("restore security inheritance: %w", err)
		}
	}
	actual, err := windows.GetSecurityInfo(staged, windows.SE_FILE_OBJECT, windows.BACKUP_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("read back complete staged security descriptor: %w", err)
	}
	// An exact comparison is deliberately conservative: unsupported controls,
	// changed inheritance, and any normalization we cannot prove safe reject
	// publication rather than silently broadening access to the new content.
	if !actual.IsValid() || !bytes.Equal(outputSecurityDescriptorBytes(descriptor), outputSecurityDescriptorBytes(actual)) {
		return fmt.Errorf("complete staged security descriptor differs from source")
	}
	return nil
}

func reopenOutputSecurity(file *os.File, access uint32) (windows.Handle, error) {
	if file == nil {
		return windows.InvalidHandle, os.ErrInvalid
	}
	if err := outputReOpenFile.Find(); err != nil {
		return windows.InvalidHandle, err
	}
	// ReOpenFile reopens the file object, not its pathname. A concurrent rename
	// or pathname replacement cannot redirect either security operation.
	result, _, err := outputReOpenFile.Call(file.Fd(), uintptr(access),
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_FLAG_BACKUP_SEMANTICS)
	runtime.KeepAlive(file)
	if windows.Handle(result) == windows.InvalidHandle {
		return windows.InvalidHandle, err
	}
	return windows.Handle(result), nil
}

func outputSecurityDescriptorBytes(descriptor *windows.SECURITY_DESCRIPTOR) []byte {
	return unsafe.Slice((*byte)(unsafe.Pointer(descriptor)), int(descriptor.Length()))
}
