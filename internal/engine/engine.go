// Package engine runs a reproducer against many releases and decides, for each
// one, what the run proved.
package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kubaleroy/whichver/internal/ecosystem"
	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/ranges"
	"github.com/kubaleroy/whichver/internal/sandbox"
)

// Modes and dependency policies.
const (
	ModeAll  = "all"
	ModeFast = "fast"

	DepsReleaseDate = "release-date"
	DepsLatest      = "latest"
)

// Config describes one run.
type Config struct {
	Eco     ecosystem.Ecosystem
	Package string
	Repro   *Reproducer
	Rules   []Rule
	With    []string
	Mode    string
	Deps    string
	// Keep selects the kinds of release to look at; nil means all of them.
	Keep func(model.Release) bool
	// Within narrows the run to a version range; nil means no limit.
	Within func(version string) bool
	// Runtimes, when set, replaces the ecosystem's own choice.
	Runtimes []ecosystem.Runtime
	Jobs     int
	Repeat   int // runs per release; 0 means 1
	Timeout  time.Duration
	MemoryMB int

	Runner sandbox.Runner
	Client *http.Client
	Cache  *Cache

	Status   func(string)       // progress in words; may be nil
	Listed   func(total int)    // called once the releases are known; may be nil
	OnResult func(model.Result) // called from one goroutine at a time; may be nil
	Tool     string
}

// ErrNoReleases means there was nothing to test.
var ErrNoReleases = errors.New("no releases to test")

type run struct {
	Config
	images   sync.Map // image reference -> immutable ID
	cacheDir string
	slots    chan struct{}
	resultMu sync.Mutex
	started  time.Time
}

// Run executes the reproducer and returns the report. If ctx is cancelled, or
// the sandbox breaks, it returns what was finished along with the error.
func Run(ctx context.Context, cfg Config) (*model.Report, error) {
	r := &run{Config: cfg, started: time.Now().UTC()}
	if r.Jobs < 1 {
		r.Jobs = 1
	}
	if r.Repeat < 1 {
		r.Repeat = 1
	}
	if r.Timeout <= 0 {
		r.Timeout = 30 * time.Second
	}
	if r.Mode == "" {
		r.Mode = ModeAll
	}
	if r.Deps == "" {
		r.Deps = DepsReleaseDate
	}
	r.slots = make(chan struct{}, r.Jobs)
	rels, err := List(ctx, cfg.Client, cfg.Eco, cfg.Package, cfg.Keep)
	if err != nil {
		return nil, err
	}
	gaps := map[int]bool{} // releases were left out before this index
	if r.Within != nil {
		var in []model.Release
		for _, x := range rels {
			if r.Within(x.Version) {
				in = append(in, x)
			} else {
				gaps[len(in)] = true
			}
		}
		rels = in
	}
	if len(rels) == 0 {
		return nil, ErrNoReleases
	}
	if r.Listed != nil {
		r.Listed(len(rels))
	}
	r.cacheDir = filepath.Join(r.Cache.Root, "downloads", r.Eco.Name())
	for _, d := range []string{r.cacheDir, filepath.Join(r.Cache.Root, "trees")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	if err := sandbox.PrepareDir(r.cacheDir); err != nil {
		return nil, err
	}

	results := make([]model.Result, len(rels))
	for i, rel := range rels {
		results[i] = model.Result{Release: rel, Verdict: model.Unknown, Reason: "not reached before the run stopped"}
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	do := func(i int) {
		res, err := r.release(ctx, rels[i])
		if err != nil {
			cancel(err)
			return
		}
		r.put(results, i, res)
	}
	if r.Mode == ModeFast {
		r.fast(ctx, results, do)
	} else {
		var wg sync.WaitGroup
		// Newest first: that is what people watching want to see first.
		for i := len(rels) - 1; i >= 0; i-- {
			if !r.acquire(ctx) {
				break
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer r.releaseSlot()
				do(i)
			}()
		}
		wg.Wait()
	}
	r.Cache.Prune()

	rep := &model.Report{
		Schema: 1, Tool: r.Tool, Ecosystem: r.Eco.Name(), Package: r.Package,
		Started: r.started, Elapsed: time.Since(r.started),
		Reproducer: r.Repro.Main, ReproSHA256: r.Repro.SHA256(), ReproSource: string(r.Repro.Files[r.Repro.Main]),
		Mode: r.Mode, Deps: r.Deps, Results: results, Intervals: intervals(results, gaps),
	}
	for _, x := range r.Rules {
		rep.Rules = append(rep.Rules, x.String())
	}
	return rep, context.Cause(ctx)
}

// intervals computes ranges that do not reach over releases left out of the
// run: what was not looked at is neither affected nor the reason to call the
// next release the fixed one.
func intervals(results []model.Result, gaps map[int]bool) []model.Interval {
	var out []model.Interval
	for from, to := 0, 1; to <= len(results); to++ {
		if to < len(results) && !gaps[to] {
			continue
		}
		for _, iv := range ranges.Compute(results[from:to]) {
			if iv.FromStart && (from > 0 || gaps[0]) {
				iv.FromStart, iv.OlderUntested = false, true
			}
			iv.NewerUntested = iv.Fixed == "" && gaps[to]
			out = append(out, iv)
		}
		from = to
	}
	return out
}

// List returns the releases of a package that keep accepts, oldest first.
func List(ctx context.Context, c *http.Client, eco ecosystem.Ecosystem, pkg string, keep func(model.Release) bool) ([]model.Release, error) {
	if err := eco.CheckName(pkg); err != nil {
		return nil, err
	}
	all, err := eco.Releases(ctx, c, pkg)
	if err != nil {
		return nil, err
	}
	var out []model.Release
	for _, x := range all {
		if keep == nil || keep(x) {
			out = append(out, x)
		}
	}
	s := eco.Scheme()
	sort.SliceStable(out, func(i, j int) bool { return s.Compare(out[i].Version, out[j].Version) < 0 })
	return out, nil
}

func (r *run) acquire(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case r.slots <- struct{}{}:
		return ctx.Err() == nil || func() bool { <-r.slots; return false }()
	}
}

func (r *run) releaseSlot() { <-r.slots }

func (r *run) put(results []model.Result, i int, res model.Result) {
	r.resultMu.Lock()
	defer r.resultMu.Unlock()
	results[i] = res
	if r.OnResult != nil {
		r.OnResult(res)
	}
}

func (r *run) status(format string, a ...any) {
	if r.Status != nil {
		r.Status(fmt.Sprintf(format, a...))
	}
}

// fast tests both ends of every release line and looks between them only where
// the answers differ. The releases it leaves out are Skipped, with the verdict
// of their neighbours as Inferred.
func (r *run) fast(ctx context.Context, results []model.Result, do func(int)) {
	lines := map[string][]int{}
	s := r.Eco.Scheme()
	for i, x := range results {
		l := s.Line(x.Version)
		lines[l] = append(lines[l], i)
	}
	test := func(is ...int) bool {
		var wg sync.WaitGroup
		for _, i := range is {
			if !r.acquire(ctx) {
				break
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer r.releaseSlot()
				do(i)
			}()
		}
		wg.Wait()
		return ctx.Err() == nil
	}
	var between func(ix []int)
	between = func(ix []int) { // both ends of ix are tested
		if len(ix) <= 2 || ctx.Err() != nil {
			return
		}
		a, b := results[ix[0]].Verdict, results[ix[len(ix)-1]].Verdict
		if a == b && a != model.Unknown {
			for _, i := range ix[1 : len(ix)-1] {
				r.put(results, i, model.Result{
					Release: results[i].Release, Verdict: model.Skipped, Inferred: a,
					Reason: fmt.Sprintf("not run; %s and %s are both %s", results[ix[0]].Version, results[ix[len(ix)-1]].Version, a),
				})
			}
			return
		}
		mid := len(ix) / 2
		if !test(ix[mid]) {
			return
		}
		var wg sync.WaitGroup
		for _, part := range [][]int{ix[:mid+1], ix[mid:]} {
			wg.Add(1)
			go func() { defer wg.Done(); between(part) }()
		}
		wg.Wait()
	}
	var wg sync.WaitGroup
	for _, ix := range lines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ends := []int{ix[0]}
			if len(ix) > 1 {
				ends = append(ends, ix[len(ix)-1])
			}
			if test(ends...) {
				between(ix)
			}
		}()
	}
	wg.Wait()
}

// release tries one release in each runtime until a run proves something.
func (r *run) release(ctx context.Context, rel model.Release) (model.Result, error) {
	res := model.Result{Release: rel, Verdict: model.Unknown, Cached: true}
	rts := r.Runtimes
	if len(rts) == 0 {
		rts = r.Eco.Runtimes(rel)
	}
	if len(rts) == 0 {
		res.Reason, res.Cached = "no runtime can run this release", false
		return res, nil
	}
	best := -1
	for _, rt := range rts {
		a, cached, err := r.attempt(ctx, rel, rt)
		if err != nil {
			return res, fmt.Errorf("%s %s on %s: %w", r.Package, rel.Version, rt.ID, err)
		}
		res.Attempts = append(res.Attempts, a)
		res.Cached = res.Cached && cached
		if best < 0 || a.Verdict != model.Unknown || rank(a.Stage) > rank(res.Attempts[best].Stage) {
			best = len(res.Attempts) - 1
		}
		// A script that hangs in one runtime will hang in the next one too.
		if a.Verdict != model.Unknown || a.TimedOut && a.Stage == "run" {
			break
		}
	}
	b := res.Attempts[best]
	res.Verdict, res.Reason, res.Runtime = b.Verdict, b.Reason, b.Runtime
	return res, nil
}

// rank orders stages by how far an attempt got.
func rank(stage string) int {
	switch stage {
	case "run":
		return 2
	case "build":
		return 1
	}
	return 0
}

func (r *run) image(ctx context.Context, ref string) (string, error) {
	if id, ok := r.images.Load(ref); ok {
		return id.(string), nil
	}
	r.status("getting container image %s", ref)
	id, err := r.Runner.EnsureImage(ctx, ref)
	if err == nil {
		r.images.Store(ref, id)
	}
	return id, err
}

func (r *run) attempt(ctx context.Context, rel model.Release, rt ecosystem.Runtime) (model.Attempt, bool, error) {
	fail := func(err error) (model.Attempt, bool, error) { return model.Attempt{}, false, err }
	var before time.Time
	depsKey := "latest " + r.started.Format(time.DateOnly)
	if r.Deps == DepsReleaseDate && !rel.Published.IsZero() {
		// A day of slack lets sibling packages of the same release in.
		before = rel.Published.Add(24 * time.Hour)
		depsKey = "before " + before.Format(time.RFC3339)
	}
	plan, err := r.Eco.Plan(ecosystem.Request{
		Package: r.Package, Release: rel, Runtime: rt,
		ReproFiles: r.Repro.Files, Main: r.Repro.Main, With: r.With, Before: before,
	})
	if err != nil {
		return fail(err)
	}
	if err := checkNetwork(plan); err != nil {
		return fail(err)
	}
	ids := map[string]string{}
	for _, s := range append([]ecosystem.Step{plan.Run}, plan.Steps...) {
		ref := s.Image
		if ref == "" {
			ref = rt.Image
		}
		if ids[ref], err = r.image(ctx, ref); err != nil {
			return fail(err)
		}
	}
	treeKey := hashJSON([]any{"tree-1", r.Runner.Name(), ids, plan.Files, plan.Steps, depsKey})
	var rules []string
	for _, x := range r.Rules {
		rules = append(rules, x.String())
	}
	key := hashJSON([]any{"attempt-3", treeKey, plan.RunFiles, plan.Run, rules, r.Timeout, r.MemoryMB, r.Repeat})
	if a, ok := r.Cache.loadAttempt(key); ok {
		return a, true, nil
	}

	a := model.Attempt{Runtime: rt.ID, Verdict: model.Unknown}
	t0 := time.Now()
	tree := r.Cache.treeDir(treeKey)
	release, ok := func() {}, false
	if !r.Cache.NoReuse {
		release, ok = r.Cache.hold(treeKey)
	}
	for try := 0; !ok; try++ {
		stop := try == 3 // another process keeps deleting it, or the package made it unreadable
		if stop {
			a.Reason = "the installed files could not be opened"
		} else if stop, err = r.build(ctx, plan, rt, tree, &a); err != nil {
			return fail(err)
		}
		if stop {
			a.Duration = time.Since(t0)
			return a, false, nil // not cached: registries and networks have bad days
		}
		release, ok = r.Cache.hold(treeKey)
	}
	defer release()
	now := time.Now()
	os.Chtimes(tree, now, now)

	mounts, cleanup, err := r.runMounts(tree, plan.RunFiles)
	if err != nil {
		return fail(err)
	}
	defer cleanup()
	a.Stage = "run"
	var d decision
	var hits int
	var proven, mixed bool // the bug was seen; a timeout and something else were
	runs := r.Repeat
	for i := 0; i < runs; i++ {
		o, err := r.Runner.Run(ctx, r.spec(plan.Run, rt, mounts, r.Timeout))
		if err != nil {
			return fail(err)
		}
		if ctx.Err() != nil {
			return fail(context.Cause(ctx))
		}
		x := decide(o, r.Rules)
		if i == 0 && x.timed && r.Repeat == 1 {
			runs = 2 // a busy machine can look like a hang; ask again
		}
		if x.verdict == model.Affected {
			hits++
		}
		// The first answer stands unless a later run shows the bug. A timeout
		// alone does not show it: it counts only if every run agrees.
		shows := x.verdict == model.Affected && !x.timed
		switch {
		case proven:
		case i == 0 || shows:
			d, proven = x, shows
			a.ExitCode, a.TimedOut, a.Output = o.ExitCode, o.TimedOut, output(o)
		case x.verdict != d.verdict:
			mixed = mixed || x.timed || d.timed
			d = decision{verdict: model.Unknown, reason: "repeated runs gave different answers"}
		}
	}
	if mixed && !proven {
		d.reason = "some runs ran out of time and others did not; try a longer --timeout"
		a.TimedOut = true // so that it is not cached
	}
	a.Verdict, a.Reason = d.verdict, d.reason
	if r.Repeat > 1 && a.Verdict == model.Affected {
		a.Reason = fmt.Sprintf("%s (in %d of %d runs)", a.Reason, hits, r.Repeat)
	}
	a.Duration = time.Since(t0)
	if a.Verdict != model.Unknown || !a.TimedOut {
		if err := r.Cache.saveAttempt(key, a); err != nil {
			return fail(fmt.Errorf("cannot write the cache: %w", err))
		}
	}
	return a, false, nil
}

// checkNetwork refuses plans in which package code could reach the network,
// directly or by leaving something behind for a later download step to run.
func checkNetwork(p ecosystem.Plan) error {
	offline := false
	for _, s := range p.Steps {
		if s.Network && offline {
			return fmt.Errorf("internal error: the %s step would download after package code has run", s.Name)
		}
		offline = offline || !s.Network
	}
	if p.Run.Network {
		return errors.New("internal error: the reproducer must not get network access")
	}
	return nil
}

var flakyRE = regexp.MustCompile(`ETIMEDOUT|ECONNRESET|ECONNREFUSED|EAI_AGAIN|ENOTFOUND|socket hang up|\b(?:429|502|503|504)\b|[Tt]emporary failure|timed? ?out|Connection reset`)

// build runs the plan's steps in a scratch directory and moves it to tree when
// all of them succeed. stop is true when a step failed; a then says why.
func (r *run) build(ctx context.Context, plan ecosystem.Plan, rt ecosystem.Runtime, tree string, a *model.Attempt) (stop bool, err error) {
	tmp, err := os.MkdirTemp(filepath.Dir(tree), "tmp-")
	if err != nil {
		return false, err
	}
	defer removeTree(tmp)
	work := filepath.Join(tmp, "work")
	if err := writeFiles(work, plan.Files); err != nil {
		return false, err
	}
	mountPoint := filepath.Join(work, "repro")
	if err := os.MkdirAll(mountPoint, 0o755); err != nil {
		return false, err
	}
	if err := sandbox.PrepareDir(work); err != nil {
		return false, err
	}
	for _, s := range plan.Steps {
		a.Stage = s.Name
		mounts := []sandbox.Mount{{Host: work, Container: "/work", Writable: true}}
		if s.Network {
			mounts = append(mounts, sandbox.Mount{Host: r.cacheDir, Container: "/cache", Writable: true})
		}
		var o sandbox.Outcome
		for try := 0; ; try++ {
			if o, err = r.Runner.Run(ctx, r.spec(s, rt, mounts, 5*time.Minute)); err != nil {
				return false, err
			}
			if ctx.Err() != nil {
				return false, context.Cause(ctx)
			}
			if !s.Network || try == 2 || o.ExitCode == 0 || !flakyRE.Match(append(append([]byte{}, o.Stdout...), o.Stderr...)) {
				break
			}
			select {
			case <-ctx.Done():
				return false, context.Cause(ctx)
			case <-time.After(time.Duration(try+1) * 2 * time.Second):
			}
		}
		if o.ExitCode != 0 || o.TimedOut || o.OOMKilled {
			a.ExitCode, a.TimedOut, a.Output = o.ExitCode, o.TimedOut, output(o)
			why := errorLine(o.Stderr)
			if why == "" {
				why = errorLine(o.Stdout)
			}
			switch {
			case o.TimedOut:
				why = "it ran out of time"
			case o.OOMKilled:
				why = "it ran out of memory"
			case why == "":
				why = fmt.Sprintf("exit code %d", o.ExitCode)
			}
			a.Reason = clip("the " + s.Name + " step failed: " + why)
			return true, nil
		}
	}
	if st, err := os.Lstat(mountPoint); err != nil || !st.IsDir() {
		a.Reason = "the package's build removed the reproducer's directory"
		return true, nil
	}
	os.Chmod(work, 0o755) // a directory without write permission can not be moved
	if err := os.Rename(work, tree); err != nil {
		if _, e := os.Stat(tree); e == nil { // rebuilt, or another process won
			if r.Cache.NoReuse {
				r.Cache.remove(tree, true)
				return false, os.Rename(work, tree)
			}
			return false, nil
		}
		return false, err
	}
	return false, nil
}

// runMounts puts the reproducer in a directory of its own and mounts it over
// the tree. So several reproducers can share one tree, and nothing a package
// planted in the tree can redirect a write on the host.
func (r *run) runMounts(tree string, files map[string][]byte) ([]sandbox.Mount, func(), error) {
	d, err := os.MkdirTemp(filepath.Dir(tree), "tmp-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { removeTree(d) }
	repro := filepath.Join(d, "repro")
	if err = writeFiles(repro, files); err == nil {
		err = sandbox.PrepareDir(repro)
	}
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return []sandbox.Mount{
		{Host: tree, Container: "/work"},
		{Host: repro, Container: "/work/repro"},
	}, cleanup, nil
}

func (r *run) spec(s ecosystem.Step, rt ecosystem.Runtime, mounts []sandbox.Mount, timeout time.Duration) sandbox.Spec {
	ref := s.Image
	if ref == "" {
		ref = rt.Image
	}
	id, _ := r.images.Load(ref)
	if s.Timeout > 0 {
		timeout = s.Timeout
	}
	dir := s.Dir
	if dir == "" {
		dir = "/work"
	}
	return sandbox.Spec{
		Image: id.(string), Argv: s.Argv, Env: s.Env, Dir: dir, Mounts: mounts,
		Network: s.Network, Trusted: s.Network, Timeout: timeout, MemoryMB: r.MemoryMB, MaxOutput: 256 << 10,
	}
}

// writeFiles writes files below dir and refuses to leave it.
func writeFiles(dir string, files map[string][]byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for name, b := range files {
		name = filepath.FromSlash(name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("file name %q leaves its directory", name)
		}
		parts := strings.Split(filepath.Dir(name), string(filepath.Separator))
		for i := range parts {
			d := filepath.Join(parts[:i+1]...)
			if d == "." {
				continue
			}
			if err := root.Mkdir(d, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
		}
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		_, err = f.Write(b)
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// output joins both streams for the report and keeps the last 8 KB.
func output(o sandbox.Outcome) string {
	s := string(o.Stdout)
	if len(o.Stderr) > 0 {
		if s != "" && !strings.HasSuffix(s, "\n") {
			s += "\n"
		}
		s += string(o.Stderr)
	}
	if len(s) > 8<<10 {
		s = "…" + s[len(s)-8<<10:]
	}
	return strings.ToValidUTF8(s, "?")
}
