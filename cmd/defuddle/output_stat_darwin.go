//go:build darwin

package main

import (
	"os"
	"syscall"
)

func sameOutputPolicy(before, after os.FileInfo) bool {
	a, ok := before.Sys().(*syscall.Stat_t)
	b, ok2 := after.Sys().(*syscall.Stat_t)
	return ok && ok2 && a.Mode == b.Mode && a.Uid == b.Uid && a.Gid == b.Gid && a.Ctimespec == b.Ctimespec
}
