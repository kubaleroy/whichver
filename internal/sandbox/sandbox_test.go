package sandbox

import (
	"context"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const goodInfo = `{"ServerVersion":"29","OSType":"linux","NCPU":4,"MemoryLimit":true,"SwapLimit":true,"PidsLimit":true,"CpuCfsQuota":true,"SecurityOptions":["name=seccomp,profile=builtin"]}`

// fake puts a shell script in place of docker. $D is its directory; `event`
// makes it report one for the container being run.
func fake(t *testing.T, name, info, cases string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake engine is a shell script")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "info"), []byte(info), 0o600)
	os.WriteFile(filepath.Join(dir, "events"), nil, 0o600)
	script := `#!/bin/sh
D=` + dir + `
echo "$*" >> $D/log
for a; do [ "$prev" = --name ] && C=$a; prev=$a; done
event() { echo "{\"Action\":\"$1\",\"Actor\":{\"Attributes\":{\"name\":\"$C\",\"exitCode\":\"$3\"}},\"timeNano\":$2}" >> $D/events; }
case "$1" in
` + cases + `
info) cat $D/info ;;
events) exec tail -n +1 -f $D/events ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return dir
}

func detect(t *testing.T, o Options) *engine {
	t.Helper()
	r, err := Detect(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	e := r.(*engine)
	e.pullDelay = time.Millisecond
	return e
}

func noProxy(t *testing.T) {
	for _, k := range append([]string{"SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS"}, proxyVars...) {
		t.Setenv(k, "")
		t.Setenv(strings.ToLower(k), "")
	}
}

func TestRunMapping(t *testing.T) {
	noProxy(t)
	for _, c := range []struct {
		name, run string
		want      Outcome
		err       string
	}{
		{"ok", `event start 1000; echo hi; echo err >&2; event die 3000 0`, Outcome{Stdout: []byte("hi\n"), Stderr: []byte("err\n"), Duration: 2000}, ""},
		{"own 125", `event start 1000; echo "docker: Error response from daemon: no" >&2; event die 3000 125; exit 125`,
			Outcome{ExitCode: 125, Stderr: []byte("docker: Error response from daemon: no\n"), Duration: 2000}, ""},
		{"oom", `event start 1000; event oom 2000; event die 3000 137; exit 137`, Outcome{ExitCode: 137, OOMKilled: true, Duration: 2000}, ""},
		{"plain 137", `event start 1000; event die 3000 137; exit 137`, Outcome{ExitCode: 137, Duration: 2000}, ""},
		{"not created", `echo "docker: Error response from daemon: bad thing at http://u:hunter2@proxy/" >&2; exit 125`, Outcome{}, "bad thing at http://***@proxy/"},
		{"not started", `event die 3000 127; echo "docker: Error response from daemon: OCI" >&2; exit 127`, Outcome{}, "OCI"},
		{"daemon lost", `event start 1000; echo "error waiting for container: unexpected EOF" >&2; exit 125`, Outcome{}, "unexpected EOF"},
	} {
		fake(t, "docker", goodInfo, "run) "+c.run+" ;;")
		e := detect(t, Options{})
		o, err := e.Run(context.Background(), Spec{Image: "i", Argv: []string{"x"}})
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("%s: %+v, %v", c.name, o, err)
			}
			continue
		}
		if err != nil || o.ExitCode != c.want.ExitCode || o.OOMKilled != c.want.OOMKilled || o.Duration != c.want.Duration ||
			string(o.Stdout) != string(c.want.Stdout) || string(o.Stderr) != string(c.want.Stderr) {
			t.Errorf("%s: %+v, %v", c.name, o, err)
		}
	}
}

func TestRunTimeoutKillsByName(t *testing.T) {
	noProxy(t)
	dir := fake(t, "docker", goodInfo, `run) event start 1000; echo so far; while [ ! -e $D/killed ]; do sleep 0.05; done; event die 9000 137; exit 137 ;;
kill) echo "$2" > $D/killed ;;`)
	e := detect(t, Options{})
	o, err := e.Run(context.Background(), Spec{Image: "i", Argv: []string{"x"}, Timeout: 300 * time.Millisecond})
	if err != nil || !o.TimedOut || o.ExitCode != -1 || string(o.Stdout) != "so far\n" {
		t.Errorf("%+v, %v", o, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "killed")); !strings.HasPrefix(string(b), "whichver-") {
		t.Errorf("killed %q", b)
	}
	os.Remove(filepath.Join(dir, "killed"))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	if o, err := e.Run(ctx, Spec{Image: "i", Argv: []string{"x"}}); err != context.Canceled || !o.TimedOut {
		t.Errorf("%+v, %v", o, err)
	}
}

func TestPodman(t *testing.T) {
	noProxy(t)
	dir := fake(t, "podman", `{"host":{"cpus":2,"cgroupControllers":["cpu","memory","pids"],"security":{"rootless":true,"seccompEnabled":true,"selinuxEnabled":true}}}`,
		`run) echo hi; exit 137 ;;
container) echo '{"Running":false,"OOMKilled":true,"ExitCode":137,"StartedAt":"2026-01-01T00:00:00Z","FinishedAt":"2026-01-01T00:00:02Z"}' ;;`)
	e := detect(t, Options{Engine: "podman"})
	o, err := e.Run(context.Background(), Spec{Image: "i", Argv: []string{"x"}, Mounts: []Mount{{dir, "/w", false}}})
	if err != nil || !o.OOMKilled || o.ExitCode != 137 || o.Duration != 2*time.Second {
		t.Errorf("%+v, %v", o, err)
	}
	log, _ := os.ReadFile(filepath.Join(dir, "log"))
	for _, want := range []string{"--userns=keep-id", "--http-proxy=false", "--read-only-tmpfs=false", "readonly,relabel=shared", "\nrm -f -v -t 0 whichver-"} {
		if !strings.Contains(string(log), want) {
			t.Errorf("no %q in %s", want, log)
		}
	}
}

func TestDetectErrors(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("checks the wording and network options used on Linux")
	}
	noProxy(t)
	for _, c := range []struct{ name, info, cases, want string }{
		{"none", "", "", "not installed"},
		{"docker", "", `info) echo "Cannot connect to the Docker daemon at unix:///x. Is the docker daemon running?" >&2; exit 1 ;;`, "start docker"},
		{"docker", "", `info) echo "permission denied while trying to connect to the docker API" >&2; exit 1 ;;`, "docker group"},
		{"docker", `{"ServerErrors":["Cannot connect to the Docker daemon"]}`, "", "start docker"},
		{"docker", strings.Replace(goodInfo, `"linux"`, `"windows"`, 1), "", "Linux containers"},
		{"docker", strings.Replace(goodInfo, `"PidsLimit":true`, `"PidsLimit":false`, 1), "", "cannot limit"},
		{"podman", `{"host":{"cgroupControllers":["pids"]}}`, "", "cannot limit memory"},
	} {
		dir := fake(t, c.name, c.info, c.cases)
		os.Symlink("/bin/sh", filepath.Join(dir, "sh"))
		os.Symlink("/bin/cat", filepath.Join(dir, "cat"))
		t.Setenv("PATH", dir)
		if _, err := Detect(context.Background(), Options{}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
	for _, o := range []Options{{Engine: "sh"}, {InstallNetwork: "--privileged"}, {CACert: "/nonexistent"}} {
		if _, err := Detect(context.Background(), o); err == nil {
			t.Errorf("%+v accepted", o)
		}
	}
}

func TestArgs(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("checks the wording and network options used on Linux")
	}
	noProxy(t)
	t.Setenv("HTTPS_PROXY", "http://user:hunter2@127.0.0.1:3128")
	t.Setenv("no_proxy", "corp")
	fake(t, "docker", goodInfo, "")
	cfg := t.TempDir()
	os.WriteFile(filepath.Join(cfg, "config.json"), []byte(`{"proxies":{}}`), 0o600)
	t.Setenv("DOCKER_CONFIG", cfg)
	e := detect(t, Options{})
	build := func(s Spec) []string {
		s.Image, s.Argv = "img", []string{"cmd", "--privileged", "-v"}
		s, err := s.withDefaults()
		if err != nil {
			t.Fatal(err)
		}
		return e.args(s, "n")
	}
	a := build(Spec{CPUs: 64, MemoryMB: 100})
	for _, want := range []string{"--rm", "--init", "--pull=never", "--cap-drop=ALL", "--security-opt=no-new-privileges", "--read-only",
		"--network=none", "--memory=100m", "--memory-swap=100m", "--cpus=4.00", "--pids-limit=512", "--ulimit=core=0:0",
		"--log-driver=none", "--env=HOME=/tmp", "--env=HTTPS_PROXY=", "--env=https_proxy="} {
		if !slices.Contains(a, want) {
			t.Errorf("no %s in %q", want, a)
		}
	}
	if tail := a[len(a)-8:]; !slices.Equal(tail, []string{"--entrypoint=/bin/sh", "img", "-c", linger, "sh", "cmd", "--privileged", "-v"}) {
		t.Errorf("tail %q", tail)
	}
	n := build(Spec{Network: true, Trusted: true})
	if !slices.Contains(n, "--network=host") || !slices.Contains(n, "--env-file=/dev/fd/3") || slices.Contains(n, "--network=none") {
		t.Errorf("network step: %q", n)
	}
	if strings.Contains(strings.Join(append(a, n...), " "), "hunter2") {
		t.Error("the proxy password is on a command line")
	}
	if !slices.Contains(e.proxy, "https_proxy=http://user:hunter2@127.0.0.1:3128") || !slices.Contains(e.proxy, "NO_PROXY=corp") {
		t.Error("proxy variables are missing")
	}
}

func TestLoopbackProxy(t *testing.T) {
	for v, want := range map[string]bool{
		"http://127.0.0.1:1": true, "localhost:3128": true, "http://[::1]:1/": true, "http://u:p@LOCALHOST": true, "127.9.9.9:1": true,
		"": false, "http://proxy.corp:1": false, "http://127.0.0.1.evil.com:1": false, "http://localhost@proxy:1": false, "http://%zz": false,
	} {
		if got := loopbackProxy(v); got != want {
			t.Errorf("%q: %v", v, got)
		}
	}
}

func TestSpecRejected(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "a,b"), 0o700)
	os.Mkdir(filepath.Join(d, "a:b"), 0o700)
	os.Symlink("/etc", filepath.Join(d, "link"))
	mount := func(h, c string) func(*Spec) { return func(s *Spec) { s.Mounts = []Mount{{h, c, true}} } }
	for name, set := range map[string]func(*Spec){
		"network":       func(s *Spec) { s.Network = true },
		"image flag":    func(s *Spec) { s.Image = "--privileged" },
		"image space":   func(s *Spec) { s.Image = "a b" },
		"no image":      func(s *Spec) { s.Image = "" },
		"no argv":       func(s *Spec) { s.Argv = nil },
		"flag argv":     func(s *Spec) { s.Argv = []string{"-x"} },
		"NUL":           func(s *Spec) { s.Argv = []string{"x", "a\x00b"} },
		"env =":         func(s *Spec) { s.Env = map[string]string{"A=B": ""} },
		"env empty":     func(s *Spec) { s.Env = map[string]string{"": "x"} },
		"env newline":   func(s *Spec) { s.Env = map[string]string{"A\nB": "x"} },
		"dir relative":  func(s *Spec) { s.Dir = "x" },
		"dir proc":      func(s *Spec) { s.Dir = "/proc/self/fd/7" },
		"dir dots":      func(s *Spec) { s.Dir = "/work/../proc" },
		"host comma":    mount(d+"/a,b", "/w"),
		"host colon":    mount(d+"/a:b", "/w"),
		"host link":     mount(d+"/link", "/w"),
		"host relative": mount("x", "/w"),
		"host missing":  mount(d+"/none", "/w"),
		"host root":     mount("/", "/w"),
		"host etc":      mount("/etc", "/w"),
		"host proc":     mount("/proc", "/w"),
		"target inject": mount(d, "/w,source=/"),
		"target root":   mount(d, "/"),
		"target proc":   mount(d, "/proc/x"),
		"target tmp":    mount(d, "/tmp"),
		"target twice":  func(s *Spec) { s.Mounts = []Mount{{d, "/w", true}, {d, "/w", false}} },
		"negative":      func(s *Spec) { s.PIDs = -1 },
		"negative time": func(s *Spec) { s.Timeout = -1 },
		"NaN":           func(s *Spec) { s.CPUs = math.NaN() },
		"huge":          func(s *Spec) { s.MemoryMB = math.MaxInt },
	} {
		s := Spec{Image: "i", Argv: []string{"x"}}
		set(&s)
		if _, err := s.withDefaults(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := os.Stat("/run/docker.sock"); err == nil {
		s := Spec{Image: "i", Argv: []string{"x"}, Mounts: []Mount{{"/run/docker.sock", "/s", true}}}
		if _, err := s.withDefaults(); err == nil {
			t.Error("engine socket accepted")
		}
	}
}

func TestCapture(t *testing.T) {
	in := "0123456789abcdefghij"
	for limit := 0; limit < 25; limit++ {
		for chunk := 1; chunk < 22; chunk++ {
			c := newCapture(limit)
			for i := 0; i < len(in); i += chunk {
				c.Write([]byte(in[i:min(i+chunk, len(in))]))
			}
			want := in
			if limit < len(in) {
				want = in[:limit/2] + " [... " + strconv.Itoa(len(in)-limit) + " bytes dropped ...] " + in[len(in)-(limit-limit/2):]
			}
			if got := string(c.bytes()); got != want || c.truncated() != (limit < len(in)) {
				t.Fatalf("limit %d chunk %d: %q, want %q", limit, chunk, got, want)
			}
		}
	}
}

func TestEnsureImage(t *testing.T) {
	noProxy(t)
	dir := fake(t, "docker", goodInfo, `image) if [ -e $D/have ]; then echo sha256:abc; else echo "Error: No such image: x" >&2; exit 1; fi ;;
pull) sleep 0.1; if [ -e $D/tried ]; then touch $D/have; else touch $D/tried; echo "net/http: TLS handshake timeout" >&2; exit 1; fi ;;`)
	e := detect(t, Options{})
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx := context.Background()
			if i == 0 { // whoever gives up does not take the others along
				c, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
				defer cancel()
				e.EnsureImage(c, "x:1")
				return
			}
			if id, err := e.EnsureImage(ctx, "x:1"); id != "sha256:abc" || err != nil {
				t.Error(id, err)
			}
		}()
	}
	wg.Wait()
	log, _ := os.ReadFile(filepath.Join(dir, "log"))
	if n := strings.Count(string(log), "pull "); n != 2 {
		t.Errorf("%d pulls", n)
	}

	dir = fake(t, "docker", goodInfo, `image) echo "Error: No such image: x" >&2; exit 1 ;;
pull) echo "manifest unknown" >&2; exit 1 ;;`)
	e = detect(t, Options{})
	for range 2 {
		if _, err := e.EnsureImage(context.Background(), "x:1"); err == nil || !strings.Contains(err.Error(), "cannot pull image x:1: manifest unknown") {
			t.Error(err)
		}
	}
	log, _ = os.ReadFile(filepath.Join(dir, "log"))
	if n := strings.Count(string(log), "pull "); n != 2 {
		t.Errorf("%d pulls of a missing image in 2 calls", n)
	}
	if _, err := e.EnsureImage(context.Background(), "--all-tags"); err == nil {
		t.Error("flag accepted as image")
	}
}

func TestPrepareDirStaysInside(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no Unix permissions")
	}
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret")
	os.WriteFile(secret, nil, 0o400)
	os.Chmod(outside, 0o500)
	defer os.Chmod(outside, 0o700)
	d := filepath.Join(t.TempDir(), "new", "work")
	if err := PrepareDir(d); err != nil {
		t.Fatal(err)
	}
	os.Symlink(outside, filepath.Join(d, "dir"))
	os.Symlink(secret, filepath.Join(d, "file"))
	os.Mkdir(filepath.Join(d, "locked"), 0o500)
	os.WriteFile(filepath.Join(d, "f"), nil, 0o400)
	if err := PrepareDir(d); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]fs.FileMode{outside: 0o500, secret: 0o400, d: 0o700, d + "/locked": 0o700, d + "/f": 0o600} {
		fi, err := os.Stat(p)
		if err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, %v", p, fi.Mode(), err)
		}
		if os.Getuid() == 0 {
			if inside := strings.HasPrefix(p, d); inside != (ownerOf(fi) == sandboxID) {
				t.Errorf("%s belongs to %d", p, ownerOf(fi))
			}
		}
	}
}

func TestOrphaned(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("on Windows no container is ever taken for an orphan")
	}
	if orphaned(ownerID()) {
		t.Error("this process counts as dead")
	}
	f := strings.Split(ownerID(), ":")
	for owner, want := range map[string]bool{
		f[0] + ":" + f[1] + ":1": true, // pid used again by another process
		f[0] + ":" + f[1] + ":":  false,
		"x:" + f[1] + ":1":       false,
		f[0] + ":-1:1":           false,
		"":                       false,
		"<no value>":             false,
	} {
		if orphaned(owner) != want {
			t.Errorf("%q: %v", owner, !want)
		}
	}
}
