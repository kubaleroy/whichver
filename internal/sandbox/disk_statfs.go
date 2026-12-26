//go:build linux || darwin

package sandbox

import "syscall"

func diskFree(path string) (bytes, inodes uint64, ok bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil {
		return 0, 0, false
	}
	return st.Bavail * uint64(st.Bsize), st.Ffree, true
}
