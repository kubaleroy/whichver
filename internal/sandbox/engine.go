package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Options configures Detect.
type Options struct {
	Engine         string // "" = first that works, "docker" or "podman"
	CACert         string // extra CA certificates (PEM file) for network steps
	InstallNetwork string // container network for network steps; "" = auto
	Logf           func(string, ...any)
}

// engine drives docker or podman through its command line.
type engine struct {
	bin    string // path of the executable
	podman bool
	// How containers run on this engine.
	user   string  // uid:gid
	userns string  // value for --userns, or ""
	cpus   float64 // CPUs the engine has; 0 = CPU limits not supported
	swap   bool    // the engine can limit swap
	selnx  bool    // podman must relabel mounts for SELinux

	net       string // network of Network steps, "" = engine default
	proxy     []string
	ca        string // PEM file to mount in Network steps, "" = none
	blankEnv  bool   // the client's config would add proxy variables by itself
	logf      func(string, ...any)
	events    eventStream
	imagesMu  sync.Mutex
	images    map[string]*pull
	pullDelay time.Duration
}

func (e *engine) Name() string {
	if e.podman {
		return "podman"
	}
	return "docker"
}

var networkName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]*$`)

// Detect finds a working container engine.
func Detect(ctx context.Context, o Options) (Runner, error) {
	if o.Logf == nil {
		o.Logf = func(string, ...any) {}
	}
	if o.InstallNetwork != "" && !networkName.MatchString(o.InstallNetwork) {
		return nil, fmt.Errorf("invalid container network %q", o.InstallNetwork)
	}
	names := []string{"docker", "podman"}
	switch o.Engine {
	case "":
	case "docker", "podman":
		names = []string{o.Engine}
	default:
		return nil, fmt.Errorf("unknown container engine %q: use docker or podman", o.Engine)
	}
	ca, err := caBundle(o.CACert, o.Logf)
	if err != nil {
		return nil, err
	}
	var problems []string
	missing := 0
	for _, name := range names {
		e, err := probe(ctx, name, o.Logf)
		if err == nil {
			e.ca = ca
			e.setupNetwork(o.InstallNetwork)
			return e, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, exec.ErrNotFound) {
			missing++
			if len(names) > 1 {
				continue
			}
		}
		problems = append(problems, name+": "+err.Error())
	}
	if missing == len(names) {
		return nil, fmt.Errorf("whichver runs old releases in containers and needs docker or podman, but %s is not installed; see https://docs.docker.com/engine/install/ or https://podman.io/docs/installation", strings.Join(names, " or "))
	}
	return nil, fmt.Errorf("no working container engine: %s", strings.Join(problems, "; "))
}

// engineInfo holds the fields we need of `docker info` and `podman info`.
type engineInfo struct {
	// docker
	ServerVersion   string
	ServerErrors    []string
	OSType          string
	NCPU            int
	MemoryLimit     bool
	SwapLimit       bool
	PidsLimit       bool
	CPUCfsQuota     bool `json:"CpuCfsQuota"`
	SecurityOptions []string
	// podman
	Host *struct {
		CPUs              int      `json:"cpus"`
		CgroupVersion     string   `json:"cgroupVersion"`
		CgroupControllers []string `json:"cgroupControllers"`
		Security          struct {
			Rootless       bool `json:"rootless"`
			SeccompEnabled bool `json:"seccompEnabled"`
			SELinuxEnabled bool `json:"selinuxEnabled"`
		} `json:"security"`
	} `json:"host"`
}

func probe(ctx context.Context, name string, logf func(string, ...any)) (*engine, error) {
	bin, err := exec.LookPath(name)
	if err != nil {
		return nil, err
	}
	e := &engine{bin: bin, logf: logf, images: map[string]*pull{}, pullDelay: time.Second}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := e.command(ctx, "info", "--format", "{{json .}}")
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errors.New("installed, but does not answer; try restarting it")
		}
		return nil, explain(name, err.Error())
	}
	var in engineInfo
	if err := json.Unmarshal(out, &in); err != nil {
		return nil, fmt.Errorf("cannot read the output of `%s info`: %w", name, err)
	}
	e.user = containerUser()
	e.events.e = e
	if h := in.Host; h != nil { // also when "docker" is podman in disguise
		e.podman = true
		if h.CPUs > 0 && slices.Contains(h.CgroupControllers, "cpu") {
			e.cpus = float64(h.CPUs)
		}
		for _, c := range []string{"memory", "pids"} {
			if !slices.Contains(h.CgroupControllers, c) {
				return nil, fmt.Errorf("cannot limit %s for containers, which running untrusted code needs (rootless podman requires cgroup v2 with the %s controller delegated to your user)", c, c)
			}
		}
		e.swap = true
		e.selnx = h.Security.SELinuxEnabled
		if h.Security.Rootless {
			e.userns = "keep-id"
		}
		if !h.Security.SeccompEnabled {
			logf("warning: podman runs without seccomp, so containers are isolated less well")
		}
	} else {
		if len(in.ServerErrors) > 0 || in.ServerVersion == "" {
			return nil, explain(name, strings.Join(in.ServerErrors, " "))
		}
		if in.OSType != "linux" {
			return nil, fmt.Errorf("runs %s containers; switch it to Linux containers", clean(in.OSType))
		}
		if !in.MemoryLimit || !in.PidsLimit {
			return nil, errors.New("cannot limit memory and processes of containers, which running untrusted code needs; enable the memory and pids cgroup controllers of the kernel")
		}
		if in.CPUCfsQuota {
			e.cpus = float64(in.NCPU)
		}
		e.swap = in.SwapLimit
		seccomp := false
		for _, s := range in.SecurityOptions {
			switch {
			case strings.HasPrefix(s, "name=seccomp"):
				seccomp = !strings.Contains(s, "unconfined")
			case strings.HasPrefix(s, "name=rootless"):
				// The daemon already runs as an ordinary user, and container
				// uid 0 is that user. Any other uid could not use the mounts.
				e.user = "0:0"
			case strings.HasPrefix(s, "name=userns"):
				// Remapped ids would not own the work directories.
				e.userns = "host"
			}
		}
		if !seccomp {
			logf("warning: docker runs without its default seccomp profile, so containers are isolated less well")
		}
		e.blankEnv = clientAddsProxies()
	}
	if e.cpus == 0 {
		logf("warning: %s cannot limit CPU use of containers here", name)
	}
	return e, nil
}

// explain turns a failed `info` into something to act on.
func explain(name, msg string) error {
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "permission denied"):
		if name == "docker" {
			return errors.New("installed, but you may not use it; add yourself to the docker group (sudo usermod -aG docker $USER, then log in again) or use podman")
		}
	case strings.Contains(low, "cannot connect"), strings.Contains(low, "failed to connect"),
		strings.Contains(low, "connection refused"), strings.Contains(low, "is the docker daemon running"):
		if name == "podman" {
			return errors.New("installed, but its machine is not running; run: podman machine start")
		}
		if runtime.GOOS == "linux" {
			return errors.New("installed, but its daemon is not running; run: sudo systemctl start docker")
		}
		return errors.New("installed, but not running; start Docker Desktop")
	}
	if msg == "" {
		msg = "does not report a server version"
	}
	return errors.New(clean(msg))
}

// engineError is a failed engine command.
type engineError struct {
	verb, msg string
	err       error
}

func (e *engineError) Error() string {
	if e.msg != "" {
		return e.msg
	}
	return e.verb + ": " + e.err.Error()
}
func (e *engineError) Unwrap() error { return e.err }

// prepare builds an engine command. The client runs in its own process group,
// so that Ctrl-C in a terminal reaches only whichver, which then cleans up.
func (e *engine) prepare(args ...string) *exec.Cmd {
	cmd := exec.Command(e.bin, args...)
	cmd.Env = append(os.Environ(), "DOCKER_CLI_HINTS=false")
	cmd.WaitDelay = 5 * time.Second
	isolate(cmd)
	return cmd
}

// command runs a short engine command and returns its stdout.
func (e *engine) command(ctx context.Context, args ...string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := e.prepare(args...)
	stdout, stderr := newCapture(4<<20), newCapture(64<<10)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err := cmd.Start(); err != nil {
		return nil, &engineError{args[0], "", err}
	}
	stop := context.AfterFunc(ctx, func() { cmd.Process.Kill() })
	err := cmd.Wait()
	stop()
	if ctx.Err() != nil && err != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, &engineError{args[0], clean(string(stderr.bytes())), err}
	}
	return bytes.TrimSpace(stdout.bytes()), nil
}

var (
	urlSecret = regexp.MustCompile(`//[^/\s"']+@`)
	ansi      = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
)

// clean makes engine messages fit for an error: one line, no passwords, no
// terminal control sequences.
func clean(s string) string {
	s = ansi.ReplaceAllString(s, "")
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "Run '") || strings.HasPrefix(l, "See '") {
			continue
		}
		for _, p := range []string{"docker: ", "Error: ", "Error response from daemon: "} {
			l = strings.TrimPrefix(l, p)
		}
		keep = append(keep, l)
	}
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7f && r < 0xa0 {
			return ' '
		}
		return r
	}, strings.Join(keep, "; "))
	s = urlSecret.ReplaceAllString(s, "//***@")
	if len(s) > 600 {
		s = strings.ToValidUTF8(s[:600], "") + "..."
	}
	return s
}
