//go:build !linux

package postproc

import "math"

// freeSpace does not know the free space on this platform; only the
// ratio cap applies.
func freeSpace(string) (int64, error) { return math.MaxInt64, nil }
