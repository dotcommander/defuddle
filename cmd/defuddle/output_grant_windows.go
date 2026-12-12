package main

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// prepareOutputGrant seals the empty stage while retaining security handles
// that are allowed to survive a rename and restore the displaced file's policy.
func prepareOutputGrant(source, staged *os.File) (grant func() error, closeHandles func(), err error) {
	from, err := reopenOutputSecurity(source, windows.READ_CONTROL|windows.ACCESS_SYSTEM_SECURITY)
	if err != nil {
		return nil, nil, err
	}
	to, err := reopenOutputSecurity(staged, windows.READ_CONTROL|windows.WRITE_DAC|windows.WRITE_OWNER|windows.ACCESS_SYSTEM_SECURITY)
	if err != nil {
		_ = windows.CloseHandle(from)
		return nil, nil, err
	}
	closeHandles = func() { _ = windows.CloseHandle(to); _ = windows.CloseHandle(from) }
	if err = copyWindowsOutputSecurity(from, to); err != nil {
		closeHandles()
		return nil, nil, err
	}
	if err = sealWindowsOutput(to); err != nil {
		closeHandles()
		return nil, nil, err
	}
	grant = func() error {
		if err := copyWindowsOutputSecurity(from, to); err != nil {
			return errors.Join(fmt.Errorf("restore published security: %w", err), sealWindowsOutput(to))
		}
		return nil
	}
	return grant, closeHandles, nil
}

func sealWindowsOutput(handle windows.Handle) error {
	descriptor, err := windows.SecurityDescriptorFromString("D:P")
	if err != nil {
		return err
	}
	acl, _, err := descriptor.DACL()
	if err != nil {
		return err
	}
	if acl == nil || acl.AceCount != 0 {
		return fmt.Errorf("cannot construct empty output DACL")
	}
	if err := windows.SetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return err
	}
	actual, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	control, _, err := actual.Control()
	if err != nil {
		return err
	}
	acl, _, err = actual.DACL()
	if err != nil {
		return err
	}
	if control&windows.SE_DACL_PROTECTED == 0 || acl == nil || acl.AceCount != 0 {
		return fmt.Errorf("output DACL is not sealed")
	}
	return nil
}
