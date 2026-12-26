//go:build !linux

package sandbox

import (
	"os/exec"
	"strconv"
	"strings"
)

func processStart(pid int) (start string, alive bool) {
	if !processExists(pid) {
		return "", false
	}
	b, _ := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid)).Output()
	return strings.NewReplacer(" ", "", ":", ".").Replace(strings.TrimSpace(string(b))), true
}

func bootID() string { return "" }

func dieWithParent(*exec.Cmd) {}
