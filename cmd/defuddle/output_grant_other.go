//go:build !windows

package main

import "os"

func prepareOutputGrant(*os.File, *os.File) (func() error, func(), error) {
	return nil, func() {}, nil
}
