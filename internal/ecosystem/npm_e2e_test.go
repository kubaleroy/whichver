package ecosystem

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
)

// e2eDir is kept between runs for the download cache; override it with
// WHICHVER_E2E_DIR.
func e2eDir() string {
	if d := os.Getenv("WHICHVER_E2E_DIR"); d != "" {
		return d
	}
	return filepath.Join(os.TempDir(), "whichver-e2e")
}

func e2eDocker(ctx context.Context, work string, s Step, rt Runtime, repro string) (string, error) {
	image, dir := s.Image, s.Dir
	if image == "" {
		image = rt.Image
	}
	if dir == "" {
		dir = "/work"
	}
	a := []string{"run", "--rm", "--init", "--read-only", "--tmpfs", "/tmp:exec,mode=1777,size=1g", "--user", "65532:65532",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--memory", "2g", "--pids-limit", "512",
		"-e", "HOME=/tmp", "-w", dir}
	if repro != "" {
		a = append(a, "-v", work+":/work:ro", "-v", repro+":/work/repro:ro")
	} else {
		a = append(a, "-v", work+":/work")
	}
	if s.Network {
		a = append(a, "-v", filepath.Join(e2eDir(), "cache")+":/cache")
		if p := os.Getenv("HTTPS_PROXY"); p != "" {
			a = append(a, "--network", "host", "-e", "HTTPS_PROXY="+p, "-e", "https_proxy="+p)
		}
		if ca := os.Getenv("SSL_CERT_FILE"); ca != "" {
			a = append(a, "-v", ca+":/ca.pem:ro")
			for _, k := range []string{"SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS", "PIP_CERT", "REQUESTS_CA_BUNDLE"} {
				a = append(a, "-e", k+"=/ca.pem")
			}
		}
	} else {
		a = append(a, "--network", "none")
	}
	for k, v := range s.Env {
		a = append(a, "-e", k+"="+v)
	}
	timeout := s.Timeout
	if timeout == 0 {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", append(append(a, image), s.Argv...)...).CombinedOutput()
	return string(out), err
}

// e2eTry runs one plan and returns the stage it reached, "ok" for success.
func e2eTry(t *testing.T, e Ecosystem, r Request) (stage, out string) {
	p, err := e.Plan(r)
	if err != nil {
		return "plan", err.Error()
	}
	tmp, err := os.MkdirTemp(e2eDir(), "run-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmp)
	write := func(dir string, files map[string][]byte) {
		os.MkdirAll(dir, 0o777)
		for n, b := range files {
			f := filepath.Join(dir, n)
			os.MkdirAll(filepath.Dir(f), 0o777)
			if err := os.WriteFile(f, b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	work, repro := filepath.Join(tmp, "work"), filepath.Join(tmp, "repro")
	write(work, p.Files)
	write(repro, p.RunFiles)
	os.MkdirAll(filepath.Join(work, "repro"), 0o755)
	os.Chmod(tmp, 0o755)
	filepath.WalkDir(work, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			os.Chmod(p, 0o777)
		}
		return nil
	})
	for _, s := range p.Steps {
		if out, err = e2eDocker(t.Context(), work, s, r.Runtime, ""); err != nil {
			return s.Name, out
		}
	}
	built := out
	out, err = e2eDocker(t.Context(), work, p.Run, r.Runtime, repro)
	if err != nil || !strings.Contains(out, "whichver: unaffected") {
		return "run", out + "\n--- build output:\n" + built
	}
	return "ok", out
}

type e2eCase struct {
	pkg, main, script string
	sample            int // at most this many releases, evenly spread; 0 is all
	min               int // percentage that has to import

}

// e2eSweep installs and imports releases of a package and logs what failed.
func e2eSweep(t *testing.T, e Ecosystem, c e2eCase) {
	if os.Getenv("WHICHVER_E2E") != "1" {
		t.Skip("set WHICHVER_E2E=1 to run containers")
	}
	cache := filepath.Join(e2eDir(), "cache")
	if err := os.MkdirAll(cache, 0o777); err != nil {
		t.Fatal(err)
	}
	os.Chmod(cache, 0o777)
	all, err := e.Releases(t.Context(), http.DefaultClient, c.pkg)
	if err != nil {
		t.Fatal(err)
	}
	only := regexp.MustCompile(os.Getenv("WHICHVER_E2E_VERSIONS"))
	var rels []model.Release
	for _, r := range all {
		if !r.Prerelease && only.MatchString(r.Version) {
			rels = append(rels, r)
		}
	}
	sort.Slice(rels, func(i, j int) bool { return e.Scheme().Compare(rels[i].Version, rels[j].Version) < 0 })
	if n := len(rels); c.sample > 0 && n > c.sample {
		var s []model.Release
		for i := range c.sample {
			s = append(s, rels[i*(n-1)/(c.sample-1)])
		}
		rels = s
	}
	jobs := 3
	if n, err := strconv.Atoi(os.Getenv("WHICHVER_E2E_JOBS")); err == nil {
		jobs = n
	}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		slots = make(chan struct{}, jobs)
		good  int
		spent time.Duration
		first int
		used  = map[string]int{}
	)
	for _, rel := range rels {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			t0 := time.Now()
			var log bytes.Buffer
			ok := false
			for i, rt := range e.Runtimes(rel) {
				var before time.Time
				if !rel.Published.IsZero() {
					before = rel.Published.Add(24 * time.Hour)
				}
				stage, out := e2eTry(t, e, Request{Package: c.pkg, Release: rel, Runtime: rt, Before: before,
					ReproFiles: map[string][]byte{c.main: []byte(c.script)}, Main: c.main})
				if stage == "ok" {
					ok = true
					mu.Lock()
					used[rt.ID]++
					if i == 0 {
						first++
					}
					mu.Unlock()
					break
				}
				fmt.Fprintf(&log, "  %s %s: %s\n", rt.ID, stage, e2eTail(out))
			}
			mu.Lock()
			defer mu.Unlock()
			d := time.Since(t0)
			spent += d
			if ok {
				good++
			}
			if !ok || os.Getenv("WHICHVER_E2E_VERBOSE") != "" {
				t.Logf("%s %s (%s) ok=%v %.1fs\n%s", c.pkg, rel.Version, rel.Published.Format(time.DateOnly), ok, d.Seconds(), log.String())
			}
		}()
	}
	wg.Wait()
	if len(rels) == 0 {
		t.Fatal("no releases")
	}
	t.Logf("RESULT %s: %d of %d import (%d in the first runtime), %.1f s per release, runtimes %v",
		c.pkg, good, len(rels), first, spent.Seconds()/float64(len(rels)), used)
	if good*100 < c.min*len(rels) {
		t.Errorf("%s: fewer than %d%% of the releases import", c.pkg, c.min)
	}
}

func e2eTail(s string) string {
	n := 700
	if v, err := strconv.Atoi(os.Getenv("WHICHVER_E2E_TAIL")); err == nil {
		n = v
	}
	if len(s) > n {
		s = "…" + s[len(s)-n:]
	}
	return strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n    ")
}

func requireScript(pkg string) string {
	return fmt.Sprintf("var p = require(%q); if (!p) throw 1; console.log('whichver: unaffected');", pkg)
}

func TestE2ENpm(t *testing.T) {
	for _, c := range []e2eCase{
		{pkg: "minimist", min: 100},
		{pkg: "lodash", sample: 40, min: 95},
		{pkg: "ws", min: 95},
		{pkg: "node-serialize", min: 100},
		{pkg: "@hapi/hoek", sample: 10, min: 90},
		{pkg: "bcrypt", sample: 40, min: 50},
		{pkg: "express", sample: 25, min: 90},
	} {
		c.main, c.script = "poc.js", requireScript(c.pkg)
		t.Run(c.pkg, func(t *testing.T) { e2eSweep(t, npm{}, c) })
	}
}
