//go:build unix

package main

import (
	"errors"
	"os"
)

func syncOutputDirectory(path string) error {
	// #nosec G304 -- use the selected output directory only to sync its entry, not to read content.
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}
