package sandbox

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"strconv"
)

// sandboxID is the user and group of containers when whichver runs as root.
const sandboxID = 64321

func containerUser() string {
	uid, gid := containerIDs()
	return strconv.Itoa(uid) + ":" + strconv.Itoa(gid)
}

func containerIDs() (uid, gid int) {
	uid, gid = os.Getuid(), os.Getgid()
	if runtime.GOOS != "linux" || uid <= 0 {
		// Elsewhere containers run in a VM that maps file owners by itself.
		return sandboxID, sandboxID
	}
	return uid, gid
}

// PrepareDir makes a host work directory usable by the container user, and
// creates it if needed. Call it again after adding files. It is safe while
// containers use the directory, and never touches anything outside of it.
func PrepareDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	uid, gid := -1, -1
	if runtime.GOOS == "linux" && os.Getuid() == 0 {
		uid, gid = containerIDs()
	}
	if err := prepareTree(root, uid, gid, 0); err != nil {
		return fmt.Errorf("prepare %s: %w", dir, err)
	}
	return nil
}

// prepareTree works on open files below root, which cannot leave it even if a
// container swaps a directory for a symlink meanwhile.
func prepareTree(root *os.Root, uid, gid, depth int) error {
	if depth > 200 {
		return errors.New("directories are nested too deep")
	}
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	defer d.Close()
	if err := adopt(d, uid, gid, 0o700); err != nil {
		return err
	}
	entries, err := d.ReadDir(-1)
	if err != nil {
		return err
	}
	for _, it := range entries {
		switch {
		case it.IsDir():
			var sub *os.Root
			if sub, err = root.OpenRoot(it.Name()); err == nil {
				err = prepareTree(sub, uid, gid, depth+1)
				sub.Close()
			}
		case it.Type().IsRegular():
			var f *os.File
			if f, err = root.OpenFile(it.Name(), os.O_RDONLY|nonblock, 0); err == nil {
				err = adopt(f, uid, gid, 0o600)
				f.Close()
			}
		}
		// Files come and go while others use a shared directory. And without
		// root, whatever we may not open belongs to the container user anyway.
		if err != nil && !errors.Is(err, fs.ErrNotExist) && !(uid < 0 && errors.Is(err, fs.ErrPermission)) {
			return err
		}
	}
	return nil
}

// adopt gives a file to the container user, with at least the wanted mode.
func adopt(f *os.File, uid, gid int, want fs.FileMode) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if uid >= 0 && ownerOf(fi) != uid {
		if err := f.Chown(uid, gid); err != nil {
			return err
		}
	}
	if m := fi.Mode().Perm(); m&want != want {
		return f.Chmod(m | want)
	}
	return nil
}
