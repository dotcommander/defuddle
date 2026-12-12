package main

import (
	"context"
	"os"
)

func openOutputContext(ctx context.Context, path string) (*os.File, error) {
	return openWindowsContext(ctx, path, os.O_WRONLY)
}
