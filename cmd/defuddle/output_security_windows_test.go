package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestAuditWindowsSealedPolicyGrant(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	source, err := os.OpenFile(filepath.Join(dir, "original"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	staged, err := os.CreateTemp(dir, "stage")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = staged.Close() })
	const access = windows.READ_CONTROL | windows.WRITE_DAC | windows.WRITE_OWNER | windows.ACCESS_SYSTEM_SECURITY
	sourceHandle, err := reopenOutputSecurity(source, access)
	if errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Skipf("security privileges required: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(sourceHandle) })
	stageHandle, err := reopenOutputSecurity(staged, access)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = windows.CloseHandle(stageHandle) })
	grant, closeHandles, err := prepareOutputGrant(source, staged)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeHandles)
	sealed, err := windows.GetSecurityInfo(stageHandle, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sealed.DACL()
	if err != nil || acl == nil || acl.AceCount != 0 {
		t.Fatalf("stage not sealed: %v", err)
	}
	identity, err := windows.GetSecurityInfo(sourceHandle, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := identity.Owner()
	if err != nil {
		t.Fatal(err)
	}
	policy, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;" + owner.String() + ")")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := policy.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetSecurityInfo(sourceHandle, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
	if err := grant(); err != nil {
		t.Fatal(err)
	}
	want, err := windows.GetSecurityInfo(sourceHandle, windows.SE_FILE_OBJECT, windows.BACKUP_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	got, err := windows.GetSecurityInfo(stageHandle, windows.SE_FILE_OBJECT, windows.BACKUP_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(outputSecurityDescriptorBytes(want), outputSecurityDescriptorBytes(got)) {
		t.Fatal("grant did not preserve changed source security")
	}
}

func TestWindowsOutputSecurityRejectsClosedSourceBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "existing")
	if err := os.WriteFile(path, []byte("previous"), 0o600); err != nil {
		t.Fatal(err)
	}
	source, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
	staged, err := os.CreateTemp(dir, ".defuddle-*")
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Close()
	err = preserveOutputSecurity(source, staged)
	if err == nil || !strings.Contains(err.Error(), "cannot preserve complete Windows output security") {
		t.Fatalf("expected clear security preservation failure, got %v", err)
	}
	info, err := staged.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 0 {
		t.Fatal("security failure wrote content to staged output")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "previous" {
		t.Fatalf("security failure modified original: %q", content)
	}
}

func TestWindowsOutputSecurityCopiesFullProtectedPolicy(t *testing.T) {
	dir := t.TempDir()
	source, err := os.OpenFile(filepath.Join(dir, "existing"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	staged, err := os.CreateTemp(dir, ".defuddle-*")
	if err != nil {
		t.Fatal(err)
	}
	defer staged.Close()
	const access = windows.READ_CONTROL | windows.WRITE_DAC | windows.WRITE_OWNER | windows.ACCESS_SYSTEM_SECURITY
	handle, err := reopenOutputSecurity(source, access)
	if errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		t.Skipf("native policy-copy test requires pre-enabled Windows security privileges: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	identity, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.GROUP_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	owner, _, err := identity.Owner()
	if err != nil {
		t.Fatal(err)
	}
	group, _, err := identity.Group()
	if err != nil {
		t.Fatal(err)
	}
	// A protected DACL allows only the owner. The protected SACL carries a
	// mandatory integrity label, which must not disappear during replacement.
	policy, err := windows.SecurityDescriptorFromString("O:" + owner.String() + "G:" + group.String() +
		"D:P(A;;FA;;;" + owner.String() + ")S:P(ML;;NW;;;ME)")
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := policy.DACL()
	if err != nil {
		t.Fatal(err)
	}
	sacl, _, err := policy.SACL()
	if err != nil {
		t.Fatal(err)
	}
	err = windows.SetSecurityInfo(handle, windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.GROUP_SECURITY_INFORMATION|
			windows.DACL_SECURITY_INFORMATION|windows.SACL_SECURITY_INFORMATION|
			windows.LABEL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION|
			windows.PROTECTED_SACL_SECURITY_INFORMATION,
		owner, group, dacl, sacl)
	if err != nil {
		t.Fatal(err)
	}
	stagedHandle, err := reopenOutputSecurity(staged, access)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(stagedHandle)
	broadPolicy, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;WD)")
	if err != nil {
		t.Fatal(err)
	}
	broadDACL, _, err := broadPolicy.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetSecurityInfo(stagedHandle, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, broadDACL, nil); err != nil {
		t.Fatal(err)
	}
	if err := preserveOutputSecurity(source, staged); err != nil {
		t.Fatal(err)
	}
	want, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.BACKUP_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	got, err := windows.GetSecurityInfo(stagedHandle, windows.SE_FILE_OBJECT, windows.BACKUP_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(outputSecurityDescriptorBytes(want), outputSecurityDescriptorBytes(got)) {
		t.Fatal("staged output did not retain the complete owner, group, DACL, and SACL policy")
	}
}
