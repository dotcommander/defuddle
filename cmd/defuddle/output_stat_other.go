//go:build !linux && !darwin

package main

import (
	"os"
	"reflect"
)

func sameOutputPolicy(before, after os.FileInfo) bool {
	return reflect.DeepEqual(before.Sys(), after.Sys())
}
