//go:build linux

package engine

import (
	"math"
	"syscall"
)

// freeSpace returns the bytes available to unprivileged users on the file
// system of path, or -1 when unknown.
func freeSpace(path string) int64 {
	var st syscall.Statfs_t
	if path == "" || syscall.Statfs(path, &st) != nil || st.Bsize <= 0 {
		return -1
	}
	free := st.Bavail * uint64(st.Bsize)
	if free > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(free)
}
