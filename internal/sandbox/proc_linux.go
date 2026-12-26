package sandbox

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// processStart returns when a process started, "" if unknown, and whether it
// is alive.
func processStart(pid int) (start string, alive bool) {
	if !processExists(pid) {
		return "", false
	}
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return "", true // /proc may hide the processes of others
	}
	// The command name in parentheses can hold anything.
	s := string(b)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	if len(f) < 20 {
		return "", true
	}
	return f[19], f[0] != "Z" && f[0] != "X"
}

// bootID also covers the pid namespace, as pids mean nothing outside of it.
func bootID() string {
	b, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	ns, _ := os.Readlink("/proc/self/ns/pid")
	return string(b) + ns
}

func dieWithParent(cmd *exec.Cmd) { cmd.SysProcAttr.Pdeathsig = syscall.SIGKILL }
