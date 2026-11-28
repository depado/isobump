//go:build !linux && !darwin

package store

// freeSpace is unavailable here; the download then relies on write errors.
func freeSpace(string) (int64, error) { return 0, nil }
