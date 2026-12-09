//go:build !unix

package main

// Directory sync is not portable. The staged file is still synced before publication.
func syncOutputDirectory(string) error { return nil }
