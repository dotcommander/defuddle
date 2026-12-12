//go:build !linux && !darwin && !freebsd && !openbsd && !netbsd && !dragonfly

package main

import "os"

func lockOutput(*os.File) error   { return nil }
func unlockOutput(*os.File) error { return nil }

// Windows requires the destination handle to be closed before rename.
const closeOutputBeforeRename = true
