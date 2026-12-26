package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kubaleroy/whichver/internal/advisory"
	"github.com/kubaleroy/whichver/internal/ecosystem"
	"github.com/kubaleroy/whichver/internal/engine"
	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/ranges"
	"github.com/kubaleroy/whichver/internal/report"
	"github.com/kubaleroy/whichver/internal/sandbox"
)

func cmdRun(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var o options
	fs := newFlags("run", "run SCRIPT [flags]", stderr)
	o.register(fs)
	fs.StringVar(&o.advisory, "advisory", "", "also compare with this published advisory (`ID` or OSV JSON file)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("run needs one script; to start one, use \"whichver init npm:PACKAGE\"")
	}
	repro, err := loadScript(&o, pos[0])
	if err != nil {
		return err
	}
	if err := o.merge(fs, repro.Settings); err != nil {
		return err
	}
	_, err = execute(ctx, &o, repro, stdout, stderr)
	return err
}

func cmdCheck(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var o options
	fs := newFlags("check", "check ADVISORY SCRIPT [flags]", stderr)
	o.register(fs)
	strict := fs.Bool("strict", false, "exit with 1 also when the script did not reproduce the bug on a listed release")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	var script string
	switch len(pos) {
	case 1: // the script names its advisory
		script = pos[0]
	case 2:
		o.advisory, script = pos[0], pos[1]
	default:
		return usagef("check needs an advisory and a script, like: whichver check GHSA-xxxx-xxxx-xxxx poc.js")
	}
	repro, err := loadScript(&o, script)
	if err != nil {
		return err
	}
	if err := o.merge(fs, repro.Settings); err != nil {
		return err
	}
	if o.advisory == "" {
		return usagef("say which advisory to check, before the script or in a \"whichver: advisory = GHSA-...\" comment")
	}
	rep, err := execute(ctx, &o, repro, stdout, stderr)
	if err != nil {
		return err
	}
	if c := rep.Comparison; len(c.Missed) > 0 || *strict && len(c.Overclaimed) > 0 {
		return errMismatch
	}
	return nil
}

// loadScript also honours a "main" setting only from the command line, since
// the setting lives in the file it would name.
func loadScript(o *options, path string) (*engine.Reproducer, error) {
	r, err := engine.LoadReproducer(path, o.main)
	if err != nil {
		return nil, usageError{err}
	}
	return r, nil
}

func execute(ctx context.Context, o *options, repro *engine.Reproducer, stdout, stderr io.Writer) (*model.Report, error) {
	eco, pkg, err := splitPackage(o.pkg, repro.Main)
	if err != nil {
		return nil, err
	}
	rules, err := o.rules()
	if err != nil {
		return nil, err
	}
	switch {
	case o.mode != engine.ModeAll && o.mode != engine.ModeFast:
		return nil, usagef("--mode must be all or fast")
	case o.deps != engine.DepsReleaseDate && o.deps != engine.DepsLatest:
		return nil, usagef("--deps must be release-date or latest")
	case o.jobs < 1 || o.repeat < 1 || o.timeout <= 0 || o.memory < 0:
		return nil, usagef("--jobs, --repeat and --timeout must be more than zero")
	}
	cfg := engine.Config{
		Eco: eco, Package: pkg, Repro: repro, Rules: rules, With: o.with,
		Mode: o.mode, Deps: o.deps, Jobs: o.jobs, Repeat: o.repeat, Timeout: o.timeout, MemoryMB: o.memory,
		Keep: o.keep(), Tool: "whichver " + Version,
	}
	if o.versions != "" {
		c, err := ranges.ParseConstraint(o.versions, eco.Scheme())
		if err != nil {
			return nil, usageError{err}
		}
		cfg.Within = c.Match
	}
	if o.image != "" {
		cfg.Runtimes = []ecosystem.Runtime{{ID: o.image, Image: o.image}}
	}
	if err := o.checkOutputs(); err != nil {
		return nil, err
	}
	if cfg.Client, err = httpClient(o.caCert); err != nil {
		return nil, err
	}
	root := o.cacheDir
	if root == "" {
		if root, err = engine.DefaultCacheDir(); err != nil {
			return nil, err
		}
	}
	if root, err = filepath.Abs(root); err != nil {
		return nil, err
	}
	cfg.Cache = &engine.Cache{Root: root, NoReuse: o.refresh}

	// Everything that can go wrong early should, before any container starts.
	var adv *advisory.Advisory
	if o.advisory != "" {
		if strings.HasSuffix(o.advisory, ".json") {
			adv, err = advisory.LoadFile(o.advisory, eco.OSVName(), pkg)
		} else {
			adv, err = advisory.Fetch(ctx, cfg.Client, o.advisory, eco.OSVName(), pkg)
		}
		if err != nil {
			return nil, err
		}
	}
	logf := func(string, ...any) {}
	if o.verbose && !o.quiet {
		logf = func(f string, a ...any) { fmt.Fprintf(stderr, f+"\n", a...) }
	}
	if cfg.Runner, err = sandbox.Detect(ctx, sandbox.Options{Engine: o.engine, CACert: o.caCert, InstallNetwork: o.installNet, Logf: logf}); err != nil {
		return nil, err
	}
	if err := sandbox.CleanupOrphans(ctx); err != nil {
		logf("could not clean up old containers: %v", err)
	}
	var prog *report.Progress
	if !o.quiet {
		cfg.Listed = func(n int) { prog = report.NewProgress(stderr, isTTY(stderr), n) }
		cfg.OnResult = func(r model.Result) { prog.Update(r) }
		cfg.Status = func(s string) { prog.Status(s) }
	}
	rep, runErr := engine.Run(ctx, cfg)
	if prog != nil {
		prog.Done()
	}
	if rep == nil {
		return nil, runErr
	}
	if adv != nil {
		rep.Comparison = advisory.Compare(adv, rep.Results, eco.Scheme())
	}
	if runErr != nil {
		if errors.Is(runErr, context.Canceled) {
			runErr = errors.New("stopped before every release was tested; finished ones are cached, so running it again continues from here")
		}
		if done(rep) == 0 {
			return nil, runErr
		}
	}
	if err := o.write(rep, stdout); err != nil {
		return nil, err
	}
	if !o.toStdout() {
		opt := report.TermOptions{Color: !o.noColor && useColor(stdout), Width: termWidth(), Verbose: o.verbose}
		if err := report.Terminal(stdout, rep, opt); err != nil {
			return nil, err
		}
	}
	return rep, runErr
}

func done(r *model.Report) (n int) {
	for _, x := range r.Results {
		if len(x.Attempts) > 0 {
			n++
		}
	}
	return n
}

func (o *options) keep() func(model.Release) bool {
	return func(r model.Release) bool {
		return (o.pre || !r.Prerelease) && !(o.noYanked && r.Yanked)
	}
}

type format struct {
	path  string
	write func(io.Writer, *model.Report) error
}

func (o *outputs) formats() []format {
	var out []format
	for _, f := range []format{{o.html, report.HTML}, {o.json, report.JSON}, {o.markdown, report.Markdown}, {o.osv, report.OSV}, {o.ghsa, report.GHSA}} {
		if f.path != "" {
			out = append(out, f)
		}
	}
	return out
}

func (o *outputs) toStdout() bool {
	for _, f := range o.formats() {
		if f.path == "-" {
			return true
		}
	}
	return false
}

// checkOutputs finds unwritable paths before a long run, not after it.
func (o *outputs) checkOutputs() error {
	std := 0
	for _, f := range o.formats() {
		if f.path == "-" {
			std++
			continue
		}
		h, err := os.OpenFile(f.path, os.O_WRONLY|os.O_CREATE, 0o644)
		if err != nil {
			return usageError{err}
		}
		h.Close()
	}
	if std > 1 {
		return usagef("only one format can go to stdout")
	}
	return nil
}

func (o *outputs) write(rep *model.Report, stdout io.Writer) error {
	for _, f := range o.formats() {
		if f.path == "-" {
			if err := f.write(stdout, rep); err != nil {
				return err
			}
			continue
		}
		h, err := os.Create(f.path)
		if err != nil {
			return err
		}
		err = f.write(h, rep)
		if e := h.Close(); err == nil {
			err = e
		}
		if err != nil {
			return fmt.Errorf("writing %s: %w", f.path, err)
		}
	}
	return nil
}

func cmdList(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var o options
	fs := newFlags("list", "list PACKAGE [flags]", stderr)
	fs.StringVar(&o.versions, "versions", "", "list only versions in `RANGE`")
	fs.BoolVar(&o.pre, "pre", false, "list pre-releases too")
	fs.BoolVar(&o.noYanked, "no-yanked", false, "leave out yanked releases")
	fs.StringVar(&o.caCert, "ca-cert", "", "extra CA certificate `FILE`")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("list needs one package, like npm:lodash")
	}
	eco, pkg, err := splitPackage(pos[0], "")
	if err != nil {
		return err
	}
	c, err := httpClient(o.caCert)
	if err != nil {
		return err
	}
	keep := o.keep()
	if o.versions != "" {
		within, err := ranges.ParseConstraint(o.versions, eco.Scheme())
		if err != nil {
			return usageError{err}
		}
		kind := keep
		keep = func(r model.Release) bool { return kind(r) && within.Match(r.Version) }
	}
	rels, err := engine.List(ctx, c, eco, pkg, keep)
	if err != nil {
		return err
	}
	for _, r := range rels {
		var ids []string
		for _, rt := range eco.Runtimes(r) {
			ids = append(ids, rt.ID)
		}
		date, yanked := "unknown", ""
		if !r.Published.IsZero() {
			date = r.Published.Format(time.DateOnly)
		}
		if r.Yanked {
			yanked = "  yanked"
		}
		fmt.Fprintf(stdout, "%-20s %-10s  %s%s\n", r.Version, date, strings.Join(ids, " "), yanked)
	}
	fmt.Fprintf(stderr, "%d releases\n", len(rels))
	return nil
}

func cmdShow(_ context.Context, args []string, stdout, stderr io.Writer) error {
	var o outputs
	var release string
	var verbose, noColor bool
	fs := newFlags("show", "show REPORT.json [flags]", stderr)
	o.register(fs)
	fs.StringVar(&release, "release", "", "show what happened with this one `VERSION`, output included")
	fs.BoolVar(&verbose, "v", false, "list every release")
	fs.BoolVar(&noColor, "no-color", false, "no colours")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("show needs one report, saved with --json")
	}
	if err := o.checkOutputs(); err != nil {
		return err
	}
	f, err := os.Open(pos[0])
	if err != nil {
		return usageError{err}
	}
	defer f.Close()
	rep, err := report.ReadJSON(f)
	if err != nil {
		return err
	}
	if release != "" {
		for _, r := range rep.Results {
			if r.Version == release {
				return report.Release(stdout, r)
			}
		}
		return usagef("the report has no release %s", release)
	}
	if len(o.formats()) > 0 {
		return o.write(rep, stdout)
	}
	return report.Terminal(stdout, rep, report.TermOptions{Color: !noColor && useColor(stdout), Width: termWidth(), Verbose: verbose})
}

func cmdInit(_ context.Context, args []string, stdout, stderr io.Writer) error {
	var out string
	fs := newFlags("init", "init PACKAGE [-o FILE]", stderr)
	fs.StringVar(&out, "o", "", "the `FILE` to write (default: poc with the right extension)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("init needs one package, like npm:lodash")
	}
	eco, pkg, err := splitPackage(pos[0], "")
	if err != nil {
		return err
	}
	if out == "" {
		out = "poc" + eco.Extensions()[0]
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return usagef("%s exists already; choose another name with -o", out)
	}
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, eco.Template(pkg))
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Wrote %s. Fill it in, then run: whichver run %s\n", out, out)
	return nil
}

func cmdDoctor(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	var opt sandbox.Options
	fs := newFlags("doctor", "doctor [flags]", stderr)
	fs.StringVar(&opt.Engine, "engine", "", "container `ENGINE`: docker or podman")
	fs.StringVar(&opt.CACert, "ca-cert", "", "extra CA certificate `FILE`")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	opt.Logf = func(string, ...any) {}
	r, err := sandbox.Detect(ctx, opt)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Container engine: %s\n", r.Name())
	id, err := r.EnsureImage(ctx, "busybox:1.36")
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Images can be downloaded.")
	o, err := r.Run(ctx, sandbox.Spec{Image: id, Dir: "/tmp", Timeout: 20 * time.Second, Argv: []string{"sh", "-c",
		`[ "$(id -u)" != 0 ] || { echo it runs as root; exit 1; }
		touch /probe 2>/dev/null && { echo it can write to its root; exit 1; }
		[ "$(ls /sys/class/net | grep -v '^lo$' | wc -l)" = 0 ] || { echo it has a network; exit 1; }
		touch /tmp/probe`}})
	if err != nil {
		return err
	}
	if o.ExitCode != 0 {
		return fmt.Errorf("the sandbox does not isolate as it should: %s%s", o.Stdout, o.Stderr)
	}
	fmt.Fprintf(stdout, "The sandbox works: no network, no root, read-only system (%d ms per container).\n", o.Duration.Milliseconds())
	return nil
}

func httpClient(ca string) (*http.Client, error) {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 60 * time.Second
	if ca != "" {
		pem, err := os.ReadFile(ca)
		if err != nil {
			return nil, usageError{err}
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, usagef("%s holds no certificate", ca)
		}
		t.TLSClientConfig = &tls.Config{RootCAs: pool}
	}
	return &http.Client{Transport: t, Timeout: 5 * time.Minute}, nil
}

func isTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func useColor(w io.Writer) bool {
	return isTTY(w) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}

// termWidth trusts $COLUMNS; 0 lets the report choose.
func termWidth() int {
	var n int
	fmt.Sscanf(os.Getenv("COLUMNS"), "%d", &n)
	return max(n, 0)
}
