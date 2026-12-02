//go:build !unix

package main

import (
	"context"
	"time"
)

func batchDeadline(ctx context.Context, set func(time.Time) error) (func(), error) {
	if err := set(time.Time{}); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		_ = set(time.Now())
		close(done)
	})
	return func() {
		if !stop() {
			<-done
		}
		_ = set(time.Time{})
	}, nil
}
