// Package ecosystem knows package registries: how to list releases and how to
// install one of them without ever running its code with network access.
package ecosystem

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

// Runtime is a language runtime to try a release in.
type Runtime struct {
	ID    string // short and stable, e.g. "node22"
	Image string // container image reference
}

// Step is one container command of an install plan.
type Step struct {
	Name string // "install" or "build"; shown to people and stored as Attempt.Stage
	// Image overrides the runtime's image, for steps that need other tools.
	Image string
	Argv  []string
	Env   map[string]string
	Dir   string // working directory; "" means /work
	// Network is only for steps that download. Such a step must not execute
	// package code: no install scripts, no setup.py, no build.rs. If an earlier
	// step ran package code, everything under /work is hostile: use only the
	// image's own tools by absolute path, a Dir outside /work, and flags that
	// ignore config files, or the package could plant code for this step.
	//
	// Network steps also get /cache, writable, shared by all releases and kept
	// between runs, for the download caches of npm, uv, cargo and so on.
	Network bool
	Timeout time.Duration // 0 means the engine's default
}

// Plan says how to try one release in one runtime. The engine creates an empty
// host directory, writes Files into it, and mounts it at /work: writable for
// Steps, read-only for Run. Containers run as an unprivileged user with
// HOME=/tmp and a private writable /tmp. When a step fails, the release is
// Unknown in this runtime.
type Plan struct {
	Files map[string][]byte // path relative to /work -> content
	Steps []Step
	// RunFiles are the reproducer. They are mounted read-only as the directory
	// /work/repro, their names relative to it, for Run only. Files and Steps
	// must not depend on the reproducer and must leave /work/repro alone: the
	// engine keeps the tree they produce and reuses it when only the
	// reproducer changes. Install so that code in /work/repro finds the
	// package, e.g. /work/node_modules.
	RunFiles map[string][]byte
	Run      Step // the reproducer itself; Network must be false
}

// Request is the input for Plan.
type Request struct {
	Package string
	Release model.Release
	Runtime Runtime
	// ReproFiles are the reproducer's files, relative path -> content. Main is
	// the one to execute.
	ReproFiles map[string][]byte
	Main       string
	// With are extra dependencies in the ecosystem's own syntax.
	With []string
	// Before limits dependency resolution to packages published up to then.
	// Zero means no limit.
	Before time.Time
}

// Ecosystem is one package registry and its toolchain.
type Ecosystem interface {
	Name() string    // CLI prefix: "npm", "pypi", ...
	OSVName() string // OSV "ecosystem" value: "npm", "PyPI", ...
	Purl(pkg string) string
	Scheme() version.Scheme
	// CheckName rejects names that are not valid in this registry. It guards
	// URLs, paths and command lines, so it must be strict.
	CheckName(pkg string) error
	// Releases lists every installable release, in any order. Versions that
	// are not Scheme().Valid must be left out.
	Releases(ctx context.Context, c *http.Client, pkg string) ([]model.Release, error)
	// Runtimes returns the runtimes to try for a release, best guess first.
	Runtimes(r model.Release) []Runtime
	// Extensions lists the reproducer file extensions it can run, main one first.
	Extensions() []string
	// Template returns a starter reproducer for `whichver init`.
	Template(pkg string) string
	Plan(r Request) (Plan, error)
}

var registry = map[string]Ecosystem{}

// Register adds an ecosystem; call it from init.
func Register(e Ecosystem) { registry[e.Name()] = e }

// Get finds an ecosystem by name.
func Get(name string) (Ecosystem, error) {
	if e, ok := registry[strings.ToLower(name)]; ok {
		return e, nil
	}
	return nil, fmt.Errorf("unknown ecosystem %q (known: %s)", name, strings.Join(Names(), ", "))
}

// Names lists the registered ecosystems, without their aliases.
func Names() []string {
	var n []string
	for k, e := range registry {
		if k == e.Name() {
			n = append(n, k)
		}
	}
	sort.Strings(n)
	return n
}
