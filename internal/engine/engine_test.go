package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kubaleroy/whichver/internal/ecosystem"
	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/sandbox"
	"github.com/kubaleroy/whichver/internal/version"
)

// fakeEco has the releases it is told, one install step, and names the release
// in the run step so that fakeRunner knows what it is asked to run.
type fakeEco struct {
	rels []model.Release
	rts  []ecosystem.Runtime
}

func (fakeEco) Name() string           { return "fake" }
func (fakeEco) OSVName() string        { return "Fake" }
func (fakeEco) Purl(p string) string   { return "pkg:fake/" + p }
func (fakeEco) Scheme() version.Scheme { return version.SemVer() }
func (fakeEco) CheckName(string) error { return nil }
func (fakeEco) Extensions() []string   { return []string{".fake"} }
func (fakeEco) Template(string) string { return "" }
func (e fakeEco) Releases(context.Context, *http.Client, string) ([]model.Release, error) {
	return e.rels, nil
}
func (e fakeEco) Runtimes(model.Release) []ecosystem.Runtime { return e.rts }
func (e fakeEco) Plan(r ecosystem.Request) (ecosystem.Plan, error) {
	return ecosystem.Plan{
		Files:    map[string][]byte{"dep/version": []byte(r.Release.Version)},
		Steps:    []ecosystem.Step{{Name: "install", Network: true, Argv: []string{"install", r.Release.Version, r.Runtime.ID}}},
		RunFiles: r.ReproFiles,
		Run:      ecosystem.Step{Argv: []string{"run", r.Release.Version, r.Runtime.ID}},
	}, nil
}

type fakeRunner struct {
	mu    sync.Mutex
	calls []string
	fn    func(s sandbox.Spec, nth int) (sandbox.Outcome, error)
	seen  map[string]int
}

func (*fakeRunner) Name() string { return "fake" }
func (*fakeRunner) EnsureImage(_ context.Context, i string) (string, error) {
	return "sha256:" + i, nil
}
func (f *fakeRunner) Run(_ context.Context, s sandbox.Spec) (sandbox.Outcome, error) {
	k := strings.Join(s.Argv, " ")
	f.mu.Lock()
	if f.seen == nil {
		f.seen = map[string]int{}
	}
	f.calls = append(f.calls, k)
	n := f.seen[k]
	f.seen[k]++
	f.mu.Unlock()
	if s.Network != (s.Argv[0] == "install") {
		return sandbox.Outcome{}, fmt.Errorf("wrong network setting for %s", k)
	}
	return f.fn(s, n)
}

func (f *fakeRunner) count(prefix string) (n int) {
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func say(v string) sandbox.Outcome { return sandbox.Outcome{Stdout: []byte("whichver: " + v + "\n")} }

func rels(vs ...string) (out []model.Release) {
	for _, v := range vs {
		out = append(out, model.Release{Version: v, Published: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)})
	}
	return out
}

func config(t *testing.T, f *fakeRunner, vs ...string) Config {
	return Config{
		Eco:     fakeEco{rels: rels(vs...), rts: []ecosystem.Runtime{{ID: "new", Image: "new"}, {ID: "old", Image: "old"}}},
		Package: "p", Repro: &Reproducer{Main: "poc.fake", Files: map[string][]byte{"poc.fake": []byte("x")}},
		Jobs: 4, Runner: f, Cache: &Cache{Root: t.TempDir()},
	}
}

func verdicts(r *model.Report) string {
	var s []string
	for _, x := range r.Results {
		c := x.Version + "=" + string(x.Verdict)
		if x.Verdict == model.Skipped {
			c += "(" + string(x.Inferred) + ")"
		}
		s = append(s, c)
	}
	return strings.Join(s, " ")
}

func TestRunEveryReleaseAndCache(t *testing.T) {
	f := &fakeRunner{fn: func(s sandbox.Spec, _ int) (sandbox.Outcome, error) {
		if s.Argv[0] == "install" {
			return sandbox.Outcome{}, nil
		}
		if s.Argv[1] == "1.1.0" {
			return say("affected it broke"), nil
		}
		return say("unaffected"), nil
	}}
	c := config(t, f, "1.2.0", "1.0.0", "1.1.0", "1.10.0")
	rep, err := Run(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	want := "1.0.0=unaffected 1.1.0=affected 1.2.0=unaffected 1.10.0=unaffected"
	if got := verdicts(rep); got != want {
		t.Fatalf("got %s", got)
	}
	if r := rep.Results[1]; r.Reason != "it broke" || r.Runtime != "new" {
		t.Errorf("got %+v", r)
	}
	n := len(f.calls)
	rep, err = Run(context.Background(), c)
	if err != nil || verdicts(rep) != want || len(f.calls) != n || !rep.Results[0].Cached {
		t.Errorf("second run was not served from the cache: %v, %d new calls", err, len(f.calls)-n)
	}
	// An edited reproducer runs again but installs nothing.
	c.Repro = &Reproducer{Main: "poc.fake", Files: map[string][]byte{"poc.fake": []byte("y")}}
	if _, err = Run(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if i, r := f.count("install"), f.count("run"); i != 4 || r != 8 {
		t.Errorf("got %d installs and %d runs, want 4 and 8", i, r)
	}
	c.Cache = &Cache{Root: c.Cache.Root, NoReuse: true}
	if _, err = Run(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if i := f.count("install"); i != 8 {
		t.Errorf("--refresh should install again, got %d installs", i)
	}
	if left, _ := filepath.Glob(filepath.Join(c.Cache.Root, "trees", "tmp-*")); len(left) > 0 {
		t.Errorf("left behind %v", left)
	}
}

func TestRuntimeLadder(t *testing.T) {
	f := &fakeRunner{fn: func(s sandbox.Spec, _ int) (sandbox.Outcome, error) {
		switch strings.Join(s.Argv, " ") {
		case "run 1.0.0 new":
			return sandbox.Outcome{ExitCode: 1, Stderr: []byte("at x\nTypeError: primordials is not defined\n")}, nil
		case "run 1.0.0 old":
			return say("affected"), nil
		case "install 2.0.0 new", "install 2.0.0 old":
			return sandbox.Outcome{ExitCode: 1, Stderr: []byte("npm error code ENOSUCH\n")}, nil
		case "run 3.0.0 new":
			return sandbox.Outcome{ExitCode: 1, Stderr: []byte("Error: Cannot find module 'q'")}, nil
		case "install 3.0.0 old":
			return sandbox.Outcome{ExitCode: 1, Stderr: []byte("nope")}, nil
		}
		return sandbox.Outcome{}, nil
	}}
	rep, err := Run(context.Background(), config(t, f, "1.0.0", "2.0.0", "3.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	if got := verdicts(rep); got != "1.0.0=affected 2.0.0=unknown 3.0.0=unknown" {
		t.Fatal(got)
	}
	if r := rep.Results[0]; r.Runtime != "old" || len(r.Attempts) != 2 || r.Attempts[0].Reason != "the script crashed: TypeError: primordials is not defined" {
		t.Errorf("got %+v", r)
	}
	if r := rep.Results[1]; r.Reason != "the install step failed: npm error code ENOSUCH" {
		t.Errorf("got %q", r.Reason)
	}
	// The attempt that got furthest explains the result, not the last one.
	if r := rep.Results[2]; r.Reason != "the script crashed: Error: Cannot find module 'q'" {
		t.Errorf("got %q", r.Reason)
	}
}

func TestFlakyInstallIsRetried(t *testing.T) {
	f := &fakeRunner{fn: func(s sandbox.Spec, n int) (sandbox.Outcome, error) {
		if s.Argv[0] == "install" && n == 0 {
			return sandbox.Outcome{ExitCode: 1, Stderr: []byte("npm error network read ECONNRESET")}, nil
		}
		return say("unaffected"), nil
	}}
	rep, err := Run(context.Background(), config(t, f, "1.0.0"))
	if err != nil || verdicts(rep) != "1.0.0=unaffected" || f.count("install") != 2 {
		t.Errorf("%v %v %v", err, rep, f.calls)
	}
}

func TestTimeoutVerdictIsConfirmed(t *testing.T) {
	timeout, err := ParseRule(model.Affected, "timeout")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRunner{fn: func(s sandbox.Spec, n int) (sandbox.Outcome, error) {
		if s.Argv[0] == "install" {
			return sandbox.Outcome{}, nil
		}
		if s.Argv[1] == "1.0.0" || s.Argv[1] == "1.1.0" && n == 0 {
			return sandbox.Outcome{TimedOut: true, ExitCode: 137}, nil
		}
		return say("unaffected"), nil
	}}
	c := config(t, f, "1.0.0", "1.1.0", "1.2.0")
	c.Eco = fakeEco{rels: rels("1.0.0", "1.1.0", "1.2.0"), rts: []ecosystem.Runtime{{ID: "new", Image: "new"}}}
	c.Rules = []Rule{timeout}
	rep, err := Run(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if got := verdicts(rep); got != "1.0.0=affected 1.1.0=unknown 1.2.0=unaffected" {
		t.Errorf("got %s", got)
	}
}

func TestRepeatFindsRareBug(t *testing.T) {
	f := &fakeRunner{fn: func(s sandbox.Spec, n int) (sandbox.Outcome, error) {
		if n == 3 {
			return say("affected lost the race"), nil
		}
		return say("unaffected"), nil
	}}
	c := config(t, f, "1.0.0")
	c.Repeat = 5
	rep, err := Run(context.Background(), c)
	if err != nil || verdicts(rep) != "1.0.0=affected" || rep.Results[0].Reason != "lost the race (in 1 of 5 runs)" {
		t.Errorf("%v %+v", err, rep.Results)
	}
}

func TestFastMode(t *testing.T) {
	var vs []string
	for i := 0; i < 40; i++ {
		vs = append(vs, fmt.Sprintf("1.0.%d", i))
	}
	vs = append(vs, "1.1.0", "1.1.1", "1.1.2", "2.0.0")
	bad := func(v string) bool {
		var a, b, c int
		fmt.Sscanf(v, "%d.%d.%d", &a, &b, &c)
		return a == 1 && b == 0 && c >= 7 && c < 40
	}
	f := &fakeRunner{fn: func(s sandbox.Spec, _ int) (sandbox.Outcome, error) {
		if bad(s.Argv[1]) {
			return say("affected"), nil
		}
		return say("unaffected"), nil
	}}
	c := config(t, f, vs...)
	c.Mode = ModeFast
	rep, err := Run(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rep.Results {
		if (r.Effective() == model.Affected) != bad(r.Version) {
			t.Errorf("%s: %s", r.Version, r.Effective())
		}
	}
	if n := f.count("run"); n > 14 {
		t.Errorf("fast mode ran %d of %d releases", n, len(vs))
	}
}

func TestSandboxFailureStopsTheRun(t *testing.T) {
	boom := errors.New("daemon gone")
	f := &fakeRunner{fn: func(s sandbox.Spec, _ int) (sandbox.Outcome, error) {
		if s.Argv[1] == "1.1.0" {
			return sandbox.Outcome{}, boom
		}
		return say("unaffected"), nil
	}}
	c := config(t, f, "1.0.0", "1.1.0", "1.2.0")
	c.Jobs = 1
	rep, err := Run(context.Background(), c)
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	if got := verdicts(rep); got != "1.0.0=unknown 1.1.0=unknown 1.2.0=unaffected" {
		t.Errorf("got %s", got)
	}
}

func TestHostileTreeCanNotRedirectWrites(t *testing.T) {
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.Mkdir(victim, 0o755); err != nil {
		t.Fatal(err)
	}
	f := &fakeRunner{fn: func(s sandbox.Spec, _ int) (sandbox.Outcome, error) {
		if s.Argv[0] == "install" { // what a hostile build could do
			host := s.Mounts[0].Host
			os.RemoveAll(filepath.Join(host, "repro"))
			return sandbox.Outcome{}, os.Symlink(victim, filepath.Join(host, "repro"))
		}
		return say("unaffected"), nil
	}}
	rep, err := Run(context.Background(), config(t, f, "1.0.0"))
	if err != nil || verdicts(rep) != "1.0.0=unknown" {
		t.Errorf("%v %s", err, verdicts(rep))
	}
	if e, _ := os.ReadDir(victim); len(e) > 0 {
		t.Error("the package made the host write outside its tree")
	}
	if err := writeFiles(t.TempDir(), map[string][]byte{"../x": nil}); err == nil {
		t.Error("wrote outside the directory")
	}
}

func TestVersionRangeDoesNotClaimOlderReleases(t *testing.T) {
	f := &fakeRunner{fn: func(s sandbox.Spec, _ int) (sandbox.Outcome, error) { return say("affected"), nil }}
	c := config(t, f, "1.0.0", "1.1.0", "1.2.0")
	c.Within = func(v string) bool { return v != "1.0.0" }
	rep, err := Run(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Intervals) != 1 || rep.Intervals[0].FromStart || rep.Intervals[0].Introduced != "1.1.0" {
		t.Errorf("got %+v", rep.Intervals)
	}
}

func TestPackageCodeNeverPrecedesNetwork(t *testing.T) {
	down, build := ecosystem.Step{Name: "install", Network: true}, ecosystem.Step{Name: "build"}
	for _, c := range []struct {
		p  ecosystem.Plan
		ok bool
	}{
		{ecosystem.Plan{Steps: []ecosystem.Step{down, down, build, build}}, true},
		{ecosystem.Plan{Steps: []ecosystem.Step{down, build, down}}, false},
		{ecosystem.Plan{Run: ecosystem.Step{Network: true}}, false},
	} {
		if err := checkNetwork(c.p); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c.p, err)
		}
	}
}
