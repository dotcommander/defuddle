//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package main

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// lockOutput serializes cooperating writers of the same destination inode.
func lockOutput(file *os.File) error {
	if err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("lock output: %w", err)
	}
	return nil
}

func unlockOutput(file *os.File) error {
	return unix.Flock(int(file.Fd()), unix.LOCK_UN)
}

const closeOutputBeforeRename = false
