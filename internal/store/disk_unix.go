//go:build linux || darwin

package store

import "syscall"

// freeSpace reports the free bytes available to an unprivileged writer on the
// filesystem holding path.
func freeSpace(path string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}
