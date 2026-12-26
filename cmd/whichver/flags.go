package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/kubaleroy/whichver/internal/ecosystem"
	"github.com/kubaleroy/whichver/internal/engine"
	"github.com/kubaleroy/whichver/internal/model"
)

var errHelp = errors.New("help requested")

type list []string

func (l *list) String() string     { return strings.Join(*l, ", ") }
func (l *list) Set(s string) error { *l = append(*l, s); return nil }

// options are the flags of run and check.
type options struct {
	pkg, main, versions, mode, deps, advisory string
	with, affected, unaffected, absent        list
	timeout                                   time.Duration
	repeat                                    int
	pre, noYanked                             bool

	image, engine, cacheDir, caCert, installNet string
	jobs, memory                                int
	refresh, verbose, quiet, noColor            bool

	outputs
}

// outputs are the files a report can be written to; "-" is stdout.
type outputs struct{ html, json, markdown, osv, ghsa string }

func (o *outputs) register(fs *flag.FlagSet) {
	fs.StringVar(&o.html, "html", "", "write a web page report to `FILE`")
	fs.StringVar(&o.json, "json", "", "write the full report as JSON to `FILE`")
	fs.StringVar(&o.markdown, "markdown", "", "write a report to paste on GitHub to `FILE`")
	fs.StringVar(&o.osv, "osv", "", "write the affected part of an OSV record to `FILE`")
	fs.StringVar(&o.ghsa, "ghsa", "", "write the values for GitHub's advisory form to `FILE`")
}

func newFlags(name, synopsis string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // parse prints errors itself
	fs.Usage = func() {
		fs.SetOutput(stderr)
		fmt.Fprintf(stderr, "Usage: whichver %s\n\nFlags:\n", synopsis)
		fs.PrintDefaults()
		fs.SetOutput(io.Discard)
	}
	return fs
}

// parse accepts flags before, between and after the positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, errHelp
			}
			return nil, usageError{err}
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		// After "--" everything is positional.
		if used := len(args) - fs.NArg(); used > 0 && args[used-1] == "--" {
			return append(pos, fs.Args()...), nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

func (o *options) register(fs *flag.FlagSet) {
	fs.StringVar(&o.pkg, "package", "", "the `PACKAGE` to test, like npm:lodash")
	fs.StringVar(&o.pkg, "p", "", "short for --package")
	fs.StringVar(&o.main, "main", "", "the `FILE` to run when SCRIPT is a directory")
	fs.StringVar(&o.versions, "versions", "", "test only versions in `RANGE`, like \">=1.0, <2.0\"")
	fs.BoolVar(&o.pre, "pre", false, "test pre-releases too")
	fs.BoolVar(&o.noYanked, "no-yanked", false, "leave out yanked releases")
	fs.StringVar(&o.mode, "mode", engine.ModeAll, "`MODE` \"all\" runs every release; \"fast\" runs both ends of each release line and searches between them")
	fs.StringVar(&o.deps, "deps", engine.DepsReleaseDate, "`WHEN` to resolve dependencies: \"release-date\" as of each release, or \"latest\"")
	fs.Var(&o.with, "with", "also install this `DEPENDENCY` (repeatable)")
	fs.Var(&o.affected, "affected-if", "`CONDITION` that means affected: exit=N, exit!=N, timeout, oom, stdout~REGEX, stderr~REGEX, output~REGEX (repeatable)")
	fs.Var(&o.unaffected, "unaffected-if", "`CONDITION` that means unaffected (repeatable)")
	fs.Var(&o.absent, "absent-if", "`CONDITION` that means the feature does not exist yet (repeatable)")
	fs.DurationVar(&o.timeout, "timeout", 30*time.Second, "time limit for one run of the script")
	fs.IntVar(&o.repeat, "repeat", 1, "run each release `N` times; one bad run is enough for affected")

	fs.StringVar(&o.image, "image", "", "run in this container `IMAGE` instead of the automatic choice")
	fs.StringVar(&o.engine, "engine", "", "container `ENGINE`: docker or podman (default: whichever works)")
	fs.StringVar(&o.cacheDir, "cache-dir", "", "`DIR` for downloads and results")
	fs.StringVar(&o.caCert, "ca-cert", "", "extra CA certificate `FILE` for downloads behind a company proxy")
	fs.StringVar(&o.installNet, "install-network", "", "container `NETWORK` for download steps")
	fs.IntVar(&o.jobs, "jobs", max(1, min(runtime.NumCPU(), 8)), "releases to test at the same time")
	fs.IntVar(&o.memory, "memory", 0, "memory limit per container in `MB`")
	fs.BoolVar(&o.refresh, "refresh", false, "ignore cached results and installs")
	fs.BoolVar(&o.verbose, "v", false, "list every release in the terminal report")
	fs.BoolVar(&o.quiet, "quiet", false, "no progress display")
	fs.BoolVar(&o.noColor, "no-color", false, "no colours")
	o.outputs.register(fs)
}

// merge fills in what the reproducer's own comments say. Flags given on the
// command line win. Only settings that describe the bug may come from the
// script: it may be a stranger's, so it does not get to choose container
// images, limits or output files.
func (o *options) merge(fs *flag.FlagSet, settings []engine.Setting) error {
	allowed := []string{"package", "main", "versions", "mode", "deps", "with", "affected-if", "unaffected-if", "absent-if", "timeout", "repeat", "pre", "advisory"}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	given["package"] = given["package"] || given["p"]
	given["advisory"] = given["advisory"] || o.advisory != ""
	for _, s := range settings {
		if !slices.Contains(allowed, s.Key) {
			return usagef("line %d of the script: %q is not a setting a script can have (allowed: %s)", s.Line, s.Key, strings.Join(allowed, ", "))
		}
		if given[s.Key] {
			continue
		}
		if s.Key == "advisory" {
			o.advisory = s.Value
			continue
		}
		if err := fs.Set(s.Key, s.Value); err != nil {
			return usagef("line %d of the script: %s = %q: %v", s.Line, s.Key, s.Value, err)
		}
	}
	return nil
}

func (o *options) rules() ([]engine.Rule, error) {
	var out []engine.Rule
	for _, g := range []struct {
		v     model.Verdict
		conds list
	}{{model.Affected, o.affected}, {model.Unaffected, o.unaffected}, {model.Absent, o.absent}} {
		for _, c := range g.conds {
			r, err := engine.ParseRule(g.v, c)
			if err != nil {
				return nil, usageError{err}
			}
			out = append(out, r)
		}
	}
	return out, nil
}

// splitPackage reads "npm:lodash". Without a prefix, the extension of script,
// if any, decides the ecosystem.
func splitPackage(s, script string) (ecosystem.Ecosystem, string, error) {
	if s == "" {
		return nil, "", usagef("say which package to test, like --package npm:lodash, or put \"whichver: package = npm:lodash\" in a comment at the top of the script")
	}
	if pre, name, ok := strings.Cut(s, ":"); ok {
		e, err := ecosystem.Get(pre)
		if err != nil {
			return nil, "", usageError{err}
		}
		if err := e.CheckName(name); err != nil {
			return nil, "", usageError{err}
		}
		return e, name, nil
	}
	if ext := filepath.Ext(script); ext != "" {
		for _, n := range ecosystem.Names() {
			if e, _ := ecosystem.Get(n); slices.Contains(e.Extensions(), ext) {
				if err := e.CheckName(s); err != nil {
					return nil, "", usageError{err}
				}
				return e, s, nil
			}
		}
	}
	return nil, "", usagef("package %q needs a prefix, like npm:%s (known: %s)", s, s, strings.Join(ecosystem.Names(), ", "))
}
