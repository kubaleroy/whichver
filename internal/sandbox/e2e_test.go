package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	busybox = "busybox:latest"
	node    = "node:22-slim"
)

func e2e(t testing.TB) *engine {
	t.Helper()
	if os.Getenv("WHICHVER_E2E") != "1" {
		t.Skip("set WHICHVER_E2E=1 to run containers")
	}
	r, err := Detect(context.Background(), Options{Engine: os.Getenv("WHICHVER_TEST_ENGINE"), Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	return r.(*engine)
}

func image(t testing.TB, e *engine, ref string) string {
	t.Helper()
	id, err := e.EnsureImage(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func sh(t testing.TB, e *engine, script string, set func(*Spec)) Outcome {
	t.Helper()
	s := Spec{Image: image(t, e, busybox), Argv: []string{"sh", "-c", script}, Timeout: 30 * time.Second}
	if set != nil {
		set(&s)
	}
	o, err := e.Run(context.Background(), s)
	if err != nil {
		t.Fatalf("%s: %v", script, err)
	}
	return o
}

// leftovers lists the containers of this test process.
func leftovers(t testing.TB, e *engine) string {
	t.Helper()
	b, err := e.command(context.Background(), "ps", "-aq", "--filter=label="+ownerLabel+"="+ownerID())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestE2EIsolation(t *testing.T) {
	e := e2e(t)
	t.Setenv("WHICHVER_CANARY", "host-secret")
	work := filepath.Join(t.TempDir(), "work")
	if err := os.MkdirAll(filepath.Join(work, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(work, "sub", "in"), []byte("hello"), 0o600)
	if err := PrepareDir(work); err != nil {
		t.Fatal(err)
	}
	ro := t.TempDir()
	os.WriteFile(filepath.Join(ro, "f"), []byte("ro"), 0o600)
	if err := PrepareDir(ro); err != nil {
		t.Fatal(err)
	}
	o := sh(t, e, `
echo "uid=$(id -u) gid=$(id -g) groups=$(id -G)"
grep -E '^(Cap(Inh|Prm|Eff|Bnd|Amb)|NoNewPrivs|Seccomp):' /proc/self/status
echo "ifaces=$(ls /sys/class/net | tr '\n' ' ')"
echo "home=$HOME pwd=$PWD host=$(hostname)"
echo "in=$(cat sub/in)"; echo out > sub/out && echo wrote-work
echo x > /ro/f 2>/dev/null || echo ro-mount-denied
echo '#!/bin/sh
echo tmp-exec-ok' > /tmp/x; chmod +x /tmp/x; /tmp/x
echo "core=$(ulimit -c) nofile=$(ulimit -n)"
echo "tmp=$(df -m /tmp | awk 'NR==2{print $2}')"
for d in $(find / -xdev -type d 2>/dev/null) /dev /dev/shm /dev/mqueue /proc /sys /run /var/tmp /root /etc; do
  (echo x > $d/.probe) 2>/dev/null && echo "writable $d"
done
(echo x >> /etc/hosts) 2>/dev/null && echo "writable /etc/hosts"
(echo x >> /etc/resolv.conf) 2>/dev/null && echo "writable /etc/resolv.conf"
(mount -t tmpfs x /tmp) 2>/dev/null && echo can-mount
(unshare -U true) 2>/dev/null && echo can-userns
echo "env:"; env; echo "parent env:"; tr '\0' '\n' < /proc/1/environ`, func(s *Spec) {
		s.Dir = "/work"
		s.Env = map[string]string{"GIVEN": "yes, = 'quoted' \n$HOME"}
		s.MemoryMB = 256
		s.Mounts = []Mount{{work, "/work", true}, {ro, "/ro", false}}
	})
	got := string(o.Stdout)
	if o.ExitCode != 0 && o.ExitCode != 1 {
		t.Errorf("exit %d: %s", o.ExitCode, o.Stderr)
	}
	for _, want := range []string{
		"CapInh:\t0000000000000000", "CapPrm:\t0000000000000000", "CapEff:\t0000000000000000",
		"CapBnd:\t0000000000000000", "CapAmb:\t0000000000000000", "NoNewPrivs:\t1", "Seccomp:\t2",
		"ifaces=lo \n", "home=/tmp pwd=/work host=whichver", "in=hello", "wrote-work", "ro-mount-denied",
		"tmp-exec-ok", "core=0 nofile=8192", "tmp=128\n", "GIVEN=yes, = 'quoted' \n$HOME",
		"uid=" + strings.Replace(e.user, ":", " gid=", 1) + " ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(got, "uid=0 ") {
		t.Error("runs as root")
	}
	for _, bad := range []string{"host-secret", "PROXY", "proxy", "can-mount", "can-userns"} {
		if bad == "can-userns" && e.podman {
			continue // podman's default seccomp profile allows it
		}
		if strings.Contains(got, bad) {
			t.Errorf("found %q", bad)
		}
	}
	for _, l := range strings.Split(got, "\n") {
		if d, ok := strings.CutPrefix(l, "writable "); ok && d != "/tmp" && d != "/work" && d != "/dev/shm" && d != "/dev/mqueue" {
			t.Errorf("can write to %s", d)
		}
	}
	if b, err := os.ReadFile(filepath.Join(work, "sub", "out")); err != nil || string(b) != "out\n" {
		t.Errorf("work output: %q, %v", b, err)
	}
	if t.Failed() {
		t.Logf("%s", got)
	}
}

func TestE2ENoNetwork(t *testing.T) {
	e := e2e(t)
	l, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	hosts := []string{"127.0.0.1", "172.17.0.1", "1.1.1.1", "169.254.169.254", "::1"}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			hosts = append(hosts, n.IP.String())
		}
	}
	script := fmt.Sprintf(`
const net=require('net'),dns=require('dns'),dgram=require('dgram');let n=0;
const bad=m=>console.log('REACHED '+m);
for(const h of %q.split(' '))for(const p of [%d,80,53]){n++;const s=net.connect({host:h,port:p,timeout:2000});
 s.on('connect',()=>{bad(h+':'+p);s.destroy()});s.on('error',()=>{});s.on('timeout',()=>s.destroy())}
for(const d of ['registry.npmjs.org','host.docker.internal','whichver.test'])dns.lookup(d,(e,a)=>e||bad('dns '+a));
dns.setServers(['8.8.8.8','127.0.0.11']);dns.resolve4('example.com',(e,a)=>e||bad('resolve '+a));
fetch('https://registry.npmjs.org/').then(()=>bad('fetch'),()=>{});
const u=dgram.createSocket('udp4');u.on('error',()=>{});u.send('x',53,'8.8.8.8',e=>e||bad('udp'));
setTimeout(()=>{console.log('tried '+n);process.exit()},4000)`, strings.Join(hosts, " "), port)
	o := sh(t, e, "", func(s *Spec) { s.Image, s.Argv = image(t, e, node), []string{"node", "-e", script} })
	if out := string(o.Stdout); !strings.Contains(out, "tried") || strings.Contains(out, "REACHED") {
		t.Errorf("%s%s", o.Stdout, o.Stderr)
	}
}

func TestE2EExitCodes(t *testing.T) {
	e := e2e(t)
	for _, code := range []int{0, 1, 125, 126, 127, 128, 130, 137, 143, 255} {
		// A program may even imitate the engine's own message.
		o := sh(t, e, fmt.Sprintf("echo 'docker: Error response from daemon: x' >&2; exit %d", code), nil)
		if o.ExitCode != code || o.OOMKilled || o.TimedOut {
			t.Errorf("exit %d: %+v", code, o)
		}
	}
	if o := sh(t, e, "kill -9 $$", nil); o.ExitCode != 137 || o.OOMKilled {
		t.Errorf("SIGKILL: %+v", o)
	}
	if o := sh(t, e, "", func(s *Spec) { s.Argv = []string{"no-such-command"} }); o.ExitCode != 127 && !(e.podman && o.ExitCode == 1) {
		t.Errorf("missing command: %+v", o)
	}
	s := Spec{Image: "whichver.invalid/none:1", Argv: []string{"true"}}
	if o, err := e.Run(context.Background(), s); err == nil {
		t.Errorf("missing image gave an outcome: %+v", o)
	} else {
		t.Log(err)
	}
	// Created, but cannot start.
	f := filepath.Join(t.TempDir(), "f")
	os.WriteFile(f, nil, 0o644)
	s = Spec{Image: image(t, e, busybox), Argv: []string{"true"}, Mounts: []Mount{{f, "/bin", false}}}
	if o, err := e.Run(context.Background(), s); err == nil {
		t.Errorf("failed start gave an outcome: %+v", o)
	} else {
		t.Log(err)
	}
	if l := leftovers(t, e); l != "" {
		t.Errorf("left behind: %s", l)
	}
}

func TestE2EOutOfMemory(t *testing.T) {
	e := e2e(t)
	b, _ := os.ReadFile("/sys/fs/cgroup/cgroup.controllers")
	silent := e.podman && len(b) == 0
	if silent {
		t.Log("podman does not report lack of memory with cgroup v1")
	}
	// Repeated, because the report used to get lost in some of the runs.
	for i := 0; i < 20 && !silent; i++ {
		o := sh(t, e, "echo before; tail /dev/zero", func(s *Spec) { s.MemoryMB = 64 })
		if !o.OOMKilled || o.ExitCode != 137 || o.TimedOut || string(o.Stdout) != "before\n" {
			t.Fatalf("run %d: %+v", i, o)
		}
	}
	// A full /tmp is a full disk, not lack of memory.
	o := sh(t, e, "dd if=/dev/zero of=/tmp/x bs=1M count=1000; echo rc=$?", func(s *Spec) { s.MemoryMB = 64 })
	if o.OOMKilled || !strings.Contains(string(o.Stderr), "No space left") {
		t.Errorf("%+v %s", o, o.Stderr)
	}
}

func TestE2EForkBomb(t *testing.T) {
	e := e2e(t)
	began := time.Now()
	o := sh(t, e, "f() { f | f & }; while :; do f; done", func(s *Spec) { s.PIDs, s.Timeout = 64, 5*time.Second })
	if !o.TimedOut && o.ExitCode == 0 {
		t.Errorf("%+v", o)
	}
	if d := time.Since(began); d > 25*time.Second {
		t.Errorf("took %v", d)
	}
	if l := leftovers(t, e); l != "" {
		t.Errorf("left behind: %s", l)
	}
}

func TestE2EEndlessOutput(t *testing.T) {
	e := e2e(t)
	o := sh(t, e, "echo first; yes >&2 & yes", func(s *Spec) { s.Timeout, s.MaxOutput = 4*time.Second, 10000 })
	if !o.TimedOut || !o.Truncated || len(o.Stdout) > 10100 || len(o.Stderr) > 10100 || !bytes.HasPrefix(o.Stdout, []byte("first\ny\n")) {
		t.Errorf("timed out %v, truncated %v, %d + %d bytes", o.TimedOut, o.Truncated, len(o.Stdout), len(o.Stderr))
	}
	o = sh(t, e, "echo first; yes | head -c 3000000; echo; echo whichver: affected", func(s *Spec) { s.MaxOutput = 10000 })
	if o.TimedOut || !o.Truncated || !bytes.HasSuffix(o.Stdout, []byte("\nwhichver: affected\n")) {
		t.Errorf("%v %v %q", o.TimedOut, o.Truncated, o.Stdout[len(o.Stdout)-50:])
	}
}

func TestE2ETimeoutAndCancel(t *testing.T) {
	e := e2e(t)
	// Ignores polite signals and leaves children behind.
	script := `trap '' TERM INT HUP; (trap '' TERM; sleep 1000) & echo started; while :; do sleep 1000; done`
	o := sh(t, e, script, func(s *Spec) { s.Timeout = 2 * time.Second })
	if !o.TimedOut || o.ExitCode != -1 || string(o.Stdout) != "started\n" || o.Duration < 2*time.Second || o.Duration > 6*time.Second {
		t.Errorf("%+v", o)
	}
	if l := leftovers(t, e); l != "" {
		t.Errorf("left behind: %s", l)
	}
	// Cancel at any moment, also while the container is being created.
	id := image(t, e, busybox)
	for _, d := range []time.Duration{1, 5, 20, 50, 80, 120, 200, 1500} {
		ctx, cancel := context.WithTimeout(context.Background(), d*time.Millisecond)
		o, err := e.Run(ctx, Spec{Image: id, Argv: []string{"sh", "-c", script}})
		cancel()
		if err != context.DeadlineExceeded || d > 1 && !o.TimedOut {
			t.Errorf("after %dms: %+v, %v", d, o, err)
		}
	}
	if l := leftovers(t, e); l != "" {
		t.Errorf("left behind: %s", l)
	}
}

func TestE2EConcurrent(t *testing.T) {
	e := e2e(t)
	id := image(t, e, busybox)
	began := time.Now()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			o, err := e.Run(context.Background(), Spec{Image: id, Argv: []string{"sh", "-c", fmt.Sprintf("echo %d; exit %d", i, i)}})
			if err != nil || o.ExitCode != i || string(o.Stdout) != fmt.Sprintf("%d\n", i) {
				t.Errorf("%d: %+v, %v", i, o, err)
			}
		}()
	}
	wg.Wait()
	t.Logf("20 at once: %v", time.Since(began))
	if l := leftovers(t, e); l != "" {
		t.Errorf("left behind: %s", l)
	}
	if e.events.quit != nil {
		t.Error("event stream still open")
	}
}

func TestE2ENetworkStep(t *testing.T) {
	e := e2e(t)
	o := sh(t, e, "", func(s *Spec) {
		s.Image, s.Network, s.Trusted = image(t, e, node), true, true
		s.Argv = []string{"npm", "view", "is-odd@3.0.1", "version", "--cache=/tmp/npm"}
	})
	if o.ExitCode != 0 || strings.TrimSpace(string(o.Stdout)) != "3.0.1" {
		t.Errorf("%+v\n%s%s", o, o.Stdout, o.Stderr)
	}
	o = sh(t, e, "env; ls -l /whichver-ca.pem", func(s *Spec) { s.Network, s.Trusted = true, true })
	for _, v := range e.proxy {
		if !strings.Contains(string(o.Stdout), v+"\n") {
			t.Errorf("no %s in %s", strings.SplitN(v, "=", 2)[0], o.Stdout)
		}
	}
	if e.ca != "" && !strings.Contains(string(o.Stdout), "PIP_CERT=/whichver-ca.pem") {
		t.Errorf("%s%s", o.Stdout, o.Stderr)
	}
}

func TestE2EOrphans(t *testing.T) {
	e := e2e(t)
	id := image(t, e, busybox)
	dead := exec.Command("true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	owner := fmt.Sprintf("%s:%d:1", machineID(), dead.Process.Pid)
	start := func(label string) string {
		b, err := e.command(context.Background(), "run", "-d", "--rm", "--network=none", "--label="+label, id, "sleep", "300")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { e.command(context.Background(), "rm", "-f", string(b)) })
		return string(b)
	}
	orphan := start(ownerLabel + "=" + owner)
	others := []string{
		start("wv-sandbox-dev=1"), start(ownerLabel + "=" + ownerID()),
		start(ownerLabel + "=0000000000000000:1:1"), start(ownerLabel + "=nonsense"),
	}
	if err := CleanupOrphans(context.Background()); err != nil {
		t.Fatal(err)
	}
	running := func(c string) bool {
		_, err := e.command(context.Background(), "container", "inspect", c)
		return err == nil
	}
	if running(orphan) {
		t.Error("orphan survived")
	}
	for i, c := range others {
		if !running(c) {
			t.Errorf("container %d was removed", i)
		}
	}
}

func TestE2EKilledWhichver(t *testing.T) {
	if os.Getenv("WHICHVER_TEST_CHILD") == "1" {
		sh(t, e2e(t), "sleep 100", nil)
		return
	}
	e := e2e(t)
	image(t, e, busybox)
	child := exec.Command(os.Args[0], "-test.run=^TestE2EKilledWhichver$")
	child.Env = append(os.Environ(), "WHICHVER_TEST_CHILD=1")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	mine := func() string {
		b, err := e.command(context.Background(), "ps", "-q", fmt.Sprintf("--filter=name=whichver-%d-", child.Process.Pid))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for i := 0; mine() == "" && i < 100; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	CleanupOrphans(context.Background())
	if mine() == "" {
		t.Error("removed the container of a live process")
	}
	child.Process.Kill()
	child.Wait()
	if err := CleanupOrphans(context.Background()); err != nil || mine() != "" {
		t.Errorf("orphan survived: %v", err)
	}
}

func TestE2EFullDisk(t *testing.T) {
	e := e2e(t)
	dir := t.TempDir()
	if err := exec.Command("mount", "-t", "tmpfs", "-o", "size=100m", "x", dir).Run(); err != nil {
		t.Skip("cannot make a small disk: ", err)
	}
	defer exec.Command("umount", dir).Run()
	if err := PrepareDir(dir); err != nil {
		t.Fatal(err)
	}
	_, err := e.Run(context.Background(), Spec{
		Image: image(t, e, busybox), Argv: []string{"sh", "-c", "dd if=/dev/zero of=/w/x bs=1M count=80; sleep 100"},
		Mounts: []Mount{{dir, "/w", true}}, Timeout: 20 * time.Second,
	})
	if !errors.Is(err, errDiskFull) {
		t.Error(err)
	}
}

func BenchmarkE2ERun(b *testing.B) {
	e := e2e(b)
	id := image(b, e, busybox)
	for b.Loop() {
		if _, err := e.Run(context.Background(), Spec{Image: id, Argv: []string{"true"}}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkE2ERunParallel(b *testing.B) {
	e := e2e(b)
	id := image(b, e, busybox)
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := e.Run(context.Background(), Spec{Image: id, Argv: []string{"true"}}); err != nil {
				b.Fatal(err)
			}
		}
	})
}
