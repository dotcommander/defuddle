package main

import (
	"context"
	"os"
)

// openWithCancellation closes a handle opened concurrently with cancellation.
func openWithCancellation(ctx context.Context, open func() (*os.File, error), run func(context.Context, func() (int, error)) (int, error)) (*os.File, error) {
	var file *os.File
	_, err := run(ctx, func() (int, error) {
		var openErr error
		file, openErr = open()
		return 0, openErr
	})
	if err != nil && file != nil {
		_ = file.Close()
		file = nil
	}
	return file, err
}
