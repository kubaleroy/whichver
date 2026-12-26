//go:build !linux && !darwin

package sandbox

func diskFree(string) (bytes, inodes uint64, ok bool) { return 0, 0, false }
