//go:build linux || darwin

package engine

import (
	"os"
	"syscall"
)

// lockDir locks a directory against other processes, or shares it with those
// that only read. It waits for a shared lock but not for an exclusive one. ok
// is false if the lock was not to be had or the directory is gone.
func lockDir(dir string, exclusive bool) (unlock func(), ok bool) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, false
	}
	how := syscall.LOCK_SH
	if exclusive {
		how = syscall.LOCK_EX | syscall.LOCK_NB
	}
	for err = syscall.EINTR; err == syscall.EINTR; {
		err = syscall.Flock(int(f.Fd()), how)
	}
	if err == nil {
		// It may have been moved away meanwhile.
		have, err1 := f.Stat()
		now, err2 := os.Lstat(dir)
		if err1 == nil && err2 == nil && os.SameFile(have, now) {
			return func() { f.Close() }, true
		}
	}
	f.Close()
	return nil, false
}
