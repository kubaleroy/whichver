//go:build !linux && !darwin

package engine

import "os"

// lockDir only checks that the directory exists.
func lockDir(dir string, _ bool) (unlock func(), ok bool) {
	st, err := os.Lstat(dir)
	return func() {}, err == nil && st.IsDir()
}
