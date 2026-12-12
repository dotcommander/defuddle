//go:build !linux && !darwin

package main

import "os"

const sealedOutputSupported = false

func createOutputStage(parent string, _ bool) (*os.File, func(), error) {
	file, err := os.CreateTemp(parent, ".defuddle-*")
	if err != nil {
		return nil, nil, err
	}
	return file, func() { _ = os.Remove(file.Name()) }, nil
}
func sealOutput(*os.File) error                                                  { return nil }
func outputPolicyExtras(*os.File) (map[string][]byte, error)                     { return nil, nil }
func restorePublishedOutput(*os.File, *os.File, string, map[string][]byte) error { return nil }
