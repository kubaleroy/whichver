package sandbox

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ownerID names this process in the labels of its containers, as
// machine:pid:start. The start time tells it from a later process with the
// same pid, and machine covers engines shared by several hosts.
var ownerID = sync.OnceValue(func() string {
	start, _ := processStart(os.Getpid())
	return fmt.Sprintf("%s:%d:%s", machineID(), os.Getpid(), start)
})

var machineID = sync.OnceValue(func() string {
	host, _ := os.Hostname()
	return fmt.Sprintf("%x", sha256.Sum256([]byte(host+"\n"+bootID())))[:16]
})

// orphaned reports whether an owner label names a process of this machine that
// has certainly ended.
func orphaned(owner string) bool {
	f := strings.Split(owner, ":")
	if len(f) != 3 || f[0] != machineID() || f[2] == "" {
		return false
	}
	pid, err := strconv.Atoi(f[1])
	if err != nil || pid <= 0 {
		return false
	}
	start, alive := processStart(pid)
	return !alive || start != "" && start != f[2]
}

// CleanupOrphans removes containers left behind by whichver processes that
// were killed. It touches nothing else. An engine that does not work is not an
// error here; Detect reports that.
func CleanupOrphans(ctx context.Context) error {
	var errs []error
	for _, name := range []string{"docker", "podman"} {
		bin, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		errs = append(errs, (&engine{bin: bin, podman: name == "podman"}).cleanup(ctx))
	}
	return errors.Join(errs...)
}

func (e *engine) cleanup(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	label := `{{.Label "` + ownerLabel + `"}}`
	if e.podman {
		label = `{{index .Labels "` + ownerLabel + `"}}`
	}
	out, err := e.command(ctx, "ps", "-a", "--no-trunc", "--filter=label="+ownerLabel, "--format={{.ID}} "+label)
	if err != nil {
		return nil
	}
	var errs []error
	for _, l := range strings.Split(string(out), "\n") {
		id, owner, ok := strings.Cut(strings.TrimSpace(l), " ")
		if !ok || !orphaned(owner) {
			continue
		}
		if err := e.discard(ctx, id); err != nil {
			errs = append(errs, fmt.Errorf("remove leftover container %.12s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}
