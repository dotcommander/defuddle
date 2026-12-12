//go:build darwin || linux

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
)

const sealedOutputSupported = true

func createOutputStage(parent string, existing bool) (*os.File, func(), error) {
	if !existing {
		f, err := os.CreateTemp(parent, ".defuddle-*")
		if err != nil {
			return nil, nil, err
		}
		return f, func() { _ = os.Remove(f.Name()) }, nil
	}
	dir, err := os.MkdirTemp(parent, ".defuddle-*")
	if err != nil {
		return nil, nil, err
	}
	cleanupDir := func() { _ = os.Remove(dir) }
	if err := secureStageDirectory(dir); err != nil {
		cleanupDir()
		return nil, nil, err
	}
	f, err := os.CreateTemp(dir, "output-*")
	if err != nil {
		cleanupDir()
		return nil, nil, err
	}
	return f, func() { _ = os.Remove(f.Name()); cleanupDir() }, nil
}

// restorePublishedOutput takes a stable policy snapshot of the displaced file
// after publication. The published inode remains sealed until that snapshot is
// complete; it is locked until the caller closes it.
func restorePublishedOutput(original, published *os.File, path string, expectedExtras map[string][]byte) (result error) {
	defer func() {
		if result != nil {
			result = errors.Join(result, sealOutput(published))
		}
	}()
	info, err := published.Stat()
	if err != nil {
		return err
	}
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(info, current) {
		return errOutputChangedBeforeReplace
	}
	if err := verifySealedOutput(published); err != nil {
		return err
	}
	before, err := original.Stat()
	if err != nil {
		return err
	}
	witness, err := os.CreateTemp(filepath.Dir(published.Name()), "policy-*")
	if err != nil {
		return err
	}
	defer func() { _ = witness.Close(); _ = os.Remove(witness.Name()) }()
	if err := preserveOutputSecurity(original, witness); err != nil {
		return fmt.Errorf("capture displaced policy: %w", err)
	}
	extras, err := outputPolicyExtras(witness)
	if err != nil {
		return fmt.Errorf("capture displaced attributes: %w", err)
	}
	if !reflect.DeepEqual(expectedExtras, extras) {
		return fmt.Errorf("%w: security attributes changed", errOutputChangedBeforeReplace)
	}
	after, err := original.Stat()
	if err != nil {
		return err
	}
	if !sameOutputPolicy(before, after) {
		return fmt.Errorf("%w: displaced security changed", errOutputChangedBeforeReplace)
	}
	current, err = os.Lstat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(info, current) {
		return errOutputChangedBeforeReplace
	}
	if err := grantSealedOutput(witness, published); err != nil {
		return fmt.Errorf("grant published policy: %w", err)
	}
	if err := published.Sync(); err != nil {
		return err
	}
	return nil
}
