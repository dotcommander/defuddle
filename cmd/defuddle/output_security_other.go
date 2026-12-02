//go:build !darwin && !linux && !windows

package main

import (
	"fmt"
	"os"
	"runtime"
)

func preserveOutputSecurity(src, dst *os.File) error {
	return fmt.Errorf("cannot verify ownership and access controls for atomic output replacement on %s", runtime.GOOS)
}
