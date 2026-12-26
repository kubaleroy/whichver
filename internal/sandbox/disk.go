package sandbox

// diskWatch guards the host's disk: a writable mount has no size limit of its
// own, and a program must not fill the disk under everybody else.
type diskWatch []diskFloor

type diskFloor struct {
	path          string
	bytes, inodes uint64 // stop below these
}

func watchDisk(mounts []Mount) diskWatch {
	var w diskWatch
	for _, m := range mounts {
		if !m.Writable {
			continue
		}
		if b, n, ok := diskFree(m.Host); ok {
			w = append(w, diskFloor{m.Host, min(b/2, 1<<30), min(n/2, 20000)})
		}
	}
	return w
}

func (w diskWatch) low() bool {
	for _, f := range w {
		if b, n, ok := diskFree(f.path); ok && (b < f.bytes || n < f.inodes) {
			return true
		}
	}
	return false
}
