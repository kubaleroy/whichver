package sandbox

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Limits of a container when the Spec does not set them.
const (
	defaultMemoryMB  = 2048
	defaultPIDs      = 512
	defaultCPUs      = 2
	defaultTimeout   = 2 * time.Minute
	defaultMaxOutput = 1 << 20

	openFiles   = 8192
	maxFileSize = 4 << 30 // of any single file a container writes
)

const (
	ownerLabel = "whichver.owner"
	caPath     = "/whichver-ca.pem" // in the container
)

var (
	imageRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]*$`)
	envName  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
)

func checkImage(ref string) error {
	if len(ref) > 512 || !imageRef.MatchString(ref) {
		return fmt.Errorf("invalid container image reference %q", ref)
	}
	return nil
}

// checkContainerPath accepts clean absolute paths outside the kernel's file
// systems. A path such as /proc/self/fd/N has led out of containers before.
func checkContainerPath(p string) error {
	if !path.IsAbs(p) || path.Clean(p) != p || p == "/" || strings.ContainsFunc(p, unsafeInMount) {
		return fmt.Errorf("invalid container path %q", p)
	}
	for _, d := range []string{"/proc", "/sys", "/dev"} {
		if p == d || strings.HasPrefix(p, d+"/") {
			return fmt.Errorf("container path %q is not allowed", p)
		}
	}
	return nil
}

// unsafeInMount reports characters with a meaning in the engines' mount
// syntax, and control characters.
func unsafeInMount(r rune) bool {
	return r == ',' || r == ':' || r == '"' || r == '\\' || unicode.IsControl(r) || r == unicode.ReplacementChar
}

// hostPath checks the host side of a mount and resolves its symlinks.
func hostPath(p string) (string, error) {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return "", fmt.Errorf("mount source %q is not a clean absolute path", p)
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return "", fmt.Errorf("mount source: %w", err)
	}
	// Package code may have written to the directory a source lies in, so a
	// link there must not choose what gets mounted.
	if !fi.IsDir() && !fi.Mode().IsRegular() {
		return "", fmt.Errorf("mount source %q is not a directory or a regular file", p)
	}
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("mount source: %w", err)
	}
	if strings.ContainsFunc(r, unsafeInMount) {
		return "", fmt.Errorf("mount source %q has a character that container engines cannot take (one of , : \" \\)", r)
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		if h, err := filepath.EvalSymlinks(home); err == nil {
			home = h
		}
	}
	for _, d := range []string{"/", "/proc", "/sys", "/dev", "/etc", "/boot", home} {
		if r == d {
			return "", fmt.Errorf("mount source %q is not allowed", r)
		}
	}
	for _, d := range []string{"/proc/", "/sys/", "/dev/"} {
		if strings.HasPrefix(r, d) && !strings.HasPrefix(r, "/dev/shm/") {
			return "", fmt.Errorf("mount source %q is not allowed", r)
		}
	}
	return r, nil
}

// withDefaults validates a Spec and fills in the runner's defaults.
func (s Spec) withDefaults() (Spec, error) {
	if s.Network && !s.Trusted {
		return s, errors.New("refusing to run untrusted code with network access")
	}
	if err := checkImage(s.Image); err != nil {
		return s, err
	}
	if len(s.Argv) == 0 || s.Argv[0] == "" {
		return s, errors.New("no command to run")
	}
	if strings.HasPrefix(s.Argv[0], "-") {
		return s, fmt.Errorf("command %q begins with a dash", s.Argv[0])
	}
	for _, a := range s.Argv {
		if strings.ContainsRune(a, 0) {
			return s, errors.New("command contains a NUL byte")
		}
	}
	for k, v := range s.Env {
		if !envName.MatchString(k) {
			return s, fmt.Errorf("invalid environment variable name %q", k)
		}
		if strings.ContainsRune(v, 0) {
			return s, fmt.Errorf("environment variable %s contains a NUL byte", k)
		}
	}
	if s.Dir == "" {
		s.Dir = "/tmp"
	}
	if err := checkContainerPath(s.Dir); err != nil {
		return s, err
	}
	mounts := make([]Mount, len(s.Mounts))
	seen := map[string]bool{"/tmp": true, caPath: true}
	for i, m := range s.Mounts {
		host, err := hostPath(m.Host)
		if err != nil {
			return s, err
		}
		if err := checkContainerPath(m.Container); err != nil {
			return s, err
		}
		if seen[m.Container] {
			return s, fmt.Errorf("two mounts at %q", m.Container)
		}
		seen[m.Container] = true
		m.Host = host
		mounts[i] = m
	}
	s.Mounts = mounts
	if s.Timeout < 0 || s.MemoryMB < 0 || s.PIDs < 0 || s.MaxOutput < 0 ||
		s.CPUs < 0 || math.IsNaN(s.CPUs) || math.IsInf(s.CPUs, 0) || s.MemoryMB > 1<<24 {
		return s, errors.New("invalid resource limit")
	}
	if s.Timeout == 0 {
		s.Timeout = defaultTimeout
	}
	if s.MemoryMB == 0 {
		s.MemoryMB = defaultMemoryMB
	}
	s.MemoryMB = max(s.MemoryMB, 16) // engines refuse very small limits
	if s.PIDs == 0 {
		s.PIDs = defaultPIDs
	}
	if s.CPUs == 0 {
		s.CPUs = defaultCPUs
	}
	if s.MaxOutput == 0 {
		s.MaxOutput = defaultMaxOutput
	}
	return s, nil
}

// proxyVars are the variables that engine clients and tools use for proxies.
var proxyVars = []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "FTP_PROXY", "NO_PROXY"}

// linger runs the program and keeps the container for a moment if anything in
// it was killed for lack of memory. With cgroup v2, docker reads about that
// from the container's cgroup, and never hears of it if the container is gone
// first: without this, a quarter of such runs looked like a plain exit 137.
// The shell's own messages, such as "Killed", are not the program's output.
const linger = `exec 3>&2 2>/dev/null
"$@" 2>&3 3>&-
c=$?
while read -r k n; do
	[ "$k" = oom_kill ] && [ "$n" != 0 ] && sleep 0.5
done </sys/fs/cgroup/memory.events
exit $c`

// args builds the command line of a validated Spec. Secrets are not on it,
// because other users of the machine can read it.
func (e *engine) args(s Spec, name string) []string {
	mem := strconv.Itoa(s.MemoryMB) + "m"
	a := []string{"run",
		"--name", name,
		"--label", ownerLabel + "=" + ownerID(),
		"--pull=never",
		"--init",
		"--sig-proxy=false",
		"--log-driver=none",
		"--no-healthcheck",
		"--hostname=whichver",
		"--read-only",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"--cgroupns=private",
		"--ipc=private",
		"--shm-size=64m",
		"--user=" + e.user,
		"--memory=" + mem,
		"--pids-limit=" + strconv.Itoa(s.PIDs),
		"--ulimit=core=0:0",
		fmt.Sprintf("--ulimit=nofile=%d:%d", openFiles, openFiles),
		fmt.Sprintf("--ulimit=fsize=%d:%d", int64(maxFileSize), int64(maxFileSize)),
		// Files in /tmp count as memory. Half of the limit lets a full /tmp
		// fail as a full disk does, not as running out of memory.
		fmt.Sprintf("--tmpfs=/tmp:rw,exec,nosuid,nodev,mode=1777,size=%dm", max(s.MemoryMB/2, 1)),
		"--workdir=" + s.Dir,
	}
	if e.swap {
		a = append(a, "--memory-swap="+mem)
	}
	if e.cpus > 0 {
		cpus := max(math.Min(s.CPUs, e.cpus), 0.01)
		a = append(a, "--cpus="+strconv.FormatFloat(cpus, 'f', 2, 64))
	}
	if e.userns != "" {
		a = append(a, "--userns="+e.userns)
	}
	if e.podman {
		// Without --rm, because podman tells about running out of memory only
		// in the state of a finished container. Run removes it.
		a = append(a, "--http-proxy=false", "--read-only-tmpfs=false", "--image-volume=ignore")
	} else {
		a = append(a, "--rm")
	}
	env := map[string]string{"HOME": "/tmp"}
	if s.Network {
		if e.net != "" {
			a = append(a, "--network="+e.net)
		}
		if len(e.proxy) > 0 {
			a = append(a, "--env-file=/dev/fd/3")
		}
		if e.ca != "" {
			a = append(a, "--mount="+e.mount(Mount{Host: e.ca, Container: caPath}))
			for _, k := range []string{"SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS", "REQUESTS_CA_BUNDLE",
				"PIP_CERT", "CARGO_HTTP_CAINFO", "GIT_SSL_CAINFO"} {
				env[k] = caPath
			}
		}
	} else {
		a = append(a, "--network=none")
	}
	if e.blankEnv && (!s.Network || len(e.proxy) == 0) {
		for _, k := range proxyVars {
			env[k], env[strings.ToLower(k)] = "", ""
		}
	}
	for k, v := range s.Env {
		env[k] = v
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		a = append(a, "--env="+k+"="+env[k])
	}
	for _, m := range s.Mounts {
		a = append(a, "--mount="+e.mount(m))
	}
	// The image's own entrypoint must not reinterpret the command.
	if !e.podman {
		a = append(a, "--entrypoint=/bin/sh", s.Image, "-c", linger, "sh")
		return append(a, s.Argv...)
	}
	a = append(a, "--entrypoint="+s.Argv[0], s.Image)
	return append(a, s.Argv[1:]...)
}

func (e *engine) mount(m Mount) string {
	v := "type=bind,source=" + m.Host + ",target=" + m.Container
	if !m.Writable {
		v += ",readonly"
	}
	if e.selnx {
		v += ",relabel=shared"
	}
	return v
}
