package sandbox

import (
	"io/fs"
	"os/exec"
	"syscall"
)

const nonblock = 0

func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

func ownerOf(fs.FileInfo) int { return -1 }

// processExists says yes, so that no container is ever taken for an orphan.
func processExists(int) bool { return true }
