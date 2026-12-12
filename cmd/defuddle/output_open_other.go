//go:build !unix && !windows

package main

import (
	"context"
	"os"
)

func openOutputContext(ctx context.Context, path string) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_WRONLY, 0)
}
