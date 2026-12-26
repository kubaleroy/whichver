package ecosystem

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

func init() { Register(gomod{}) }

// gomod is Go modules, from proxy.golang.org. As in OSV records, each major
// version from 2 on is a package of its own: "github.com/gorilla/csrf/v2".
type gomod struct{}

const goProxy = "https://proxy.golang.org/"

var (
	//go:embed gomod_fetch.go.txt
	gomodFetchGo []byte
	//go:embed gomod_warm.go.txt
	gomodWarmGo []byte
	//go:embed gomod_run.sh
	gomodRunSH []byte
)

func (gomod) Name() string           { return "go" }
func (gomod) OSVName() string        { return "Go" }
func (gomod) Scheme() version.Scheme { return version.GoMod() }
func (gomod) Extensions() []string   { return []string{".go"} }
func (gomod) Purl(pkg string) string { return "pkg:golang/" + pkg }

var (
	goHostRE    = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+$`)
	goElemRE    = regexp.MustCompile(`^[A-Za-z0-9_~](?:[A-Za-z0-9._~-]*[A-Za-z0-9_~-])?$`)
	goVersionRE = regexp.MustCompile(`^v[0-9A-Za-z.+-]+$`)
	goQueryRE   = regexp.MustCompile(`^(?:latest|(?:<|<=|>|>=)?v[0-9]+(?:\.[0-9]+(?:\.[0-9]+[0-9A-Za-z.+-]*)?)?)$`)
)

func (gomod) CheckName(pkg string) error {
	host, rest, _ := strings.Cut(pkg, "/")
	if !strings.Contains(host, ".") {
		return fmt.Errorf("%q is not a Go module path like github.com/gorilla/mux (the standard library is not supported)", pkg)
	}
	ok := len(pkg) <= 300 && goHostRE.MatchString(host)
	if rest != "" || strings.HasSuffix(pkg, "/") {
		for _, e := range strings.Split(rest, "/") {
			ok = ok && goElemRE.MatchString(e) && !strings.Contains(e, "..")
		}
	}
	if !ok {
		return fmt.Errorf("%q is not a valid Go module path", pkg)
	}
	return nil
}

// goEscape writes capital letters as the module proxy wants them: "!a" for "A".
func goEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('!')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (gomod) get(ctx context.Context, c *http.Client, pkg, file string) ([]byte, error) {
	body, err := registryGet(ctx, c, goProxy+goEscape(pkg)+"/@"+file, "*/*", "the Go module proxy", pkg)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return io.ReadAll(io.LimitReader(body, 16<<20))
}

type goInfo struct {
	Version string
	Time    time.Time
}

func (g gomod) Releases(ctx context.Context, c *http.Client, pkg string) ([]model.Release, error) {
	if err := g.CheckName(pkg); err != nil {
		return nil, err
	}
	s := version.GoMod()
	valid := func(v string) bool { return goVersionRE.MatchString(v) && s.Valid(v) }
	list, err := g.get(ctx, c, pkg, "v/list")
	if err != nil {
		return nil, err
	}
	var rels []model.Release
	for _, v := range strings.Fields(string(list)) {
		if valid(v) {
			rels = append(rels, model.Release{Version: v, Prerelease: s.Prerelease(v)})
		}
	}
	newest := ""
	if len(rels) == 0 {
		// Never tagged: the newest commit is all that the proxy tells about.
		b, err := g.get(ctx, c, pkg, "latest")
		if err != nil {
			return nil, err
		}
		var in goInfo
		if json.Unmarshal(b, &in) != nil || !valid(in.Version) {
			return nil, fmt.Errorf("cannot read the Go module proxy's answer for %s", pkg)
		}
		return []model.Release{{Version: in.Version, Published: in.Time}}, nil
	}
	for _, r := range rels {
		// The highest release decides on retractions; any beats a pre-release.
		if newest == "" || s.Prerelease(newest) && !r.Prerelease ||
			s.Prerelease(newest) == r.Prerelease && s.Compare(newest, r.Version) < 0 {
			newest = r.Version
		}
	}
	mod, err := g.get(ctx, c, pkg, "v/"+goEscape(newest)+".mod")
	if err != nil {
		return nil, err
	}
	retracted := goRetracted(string(mod))
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		fail  error
		slots = make(chan struct{}, 8)
	)
	for i := range rels {
		r := &rels[i]
		r.Yanked = slices.ContainsFunc(retracted, func(x [2]string) bool {
			return s.Compare(x[0], r.Version) <= 0 && s.Compare(r.Version, x[1]) <= 0
		})
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			b, err := g.get(ctx, c, pkg, "v/"+goEscape(r.Version)+".info")
			var in goInfo
			if err != nil {
				mu.Lock()
				fail = err
				mu.Unlock()
			} else if json.Unmarshal(b, &in) == nil {
				r.Published = in.Time
			}
		}()
	}
	wg.Wait()
	if fail != nil {
		return nil, fail
	}
	return rels, nil
}

// goRetracted returns the version intervals that a go.mod retracts.
func goRetracted(mod string) (out [][2]string) {
	block := false
	sc := bufio.NewScanner(strings.NewReader(mod))
	for sc.Scan() {
		l, _, _ := strings.Cut(sc.Text(), "//")
		l = strings.TrimSpace(l)
		if block && l == ")" {
			block = false
			continue
		}
		if !block {
			rest, ok := strings.CutPrefix(l, "retract")
			if !ok || rest == "" || !strings.ContainsRune(" \t([", rune(rest[0])) {
				continue
			}
			if l = strings.TrimSpace(rest); l == "(" {
				block = true
				continue
			}
		}
		lo, hi := l, l
		if strings.HasPrefix(l, "[") && strings.HasSuffix(l, "]") {
			lo, hi, _ = strings.Cut(l[1:len(l)-1], ",")
		}
		lo, hi = strings.Trim(lo, " \t\"`"), strings.Trim(hi, " \t\"`")
		if s := version.GoMod(); s.Valid(lo) && s.Valid(hi) {
			out = append(out, [2]string{lo, hi})
		}
	}
	return out
}

// Runtimes starts with a current Go, which compiles nearly everything. Older
// ones help code that reaches into Go's internals or fails newer checks.
func (gomod) Runtimes(r model.Release) []Runtime {
	date := r.Published.Format(time.DateOnly)
	var out []Runtime
	for _, x := range []struct{ id, until string }{{"1.27", ""}, {"1.22", "2025-03-01"}, {"1.16", "2022-03-01"}} {
		if x.until == "" || r.Published.IsZero() || date < x.until {
			out = append(out, Runtime{ID: "go" + x.id, Image: "golang:" + x.id})
		}
	}
	return out
}

var goRuntimeRE = regexp.MustCompile(`^(?:go|(?:docker\.io/library/)?golang:)1\.([0-9]{1,4})`)

func (g gomod) Plan(r Request) (Plan, error) {
	if err := g.CheckName(r.Package); err != nil {
		return Plan{}, err
	}
	if v := r.Release.Version; !version.GoMod().Valid(v) || !goVersionRE.MatchString(v) {
		return Plan{}, fmt.Errorf("%q is not a valid Go module version", v)
	}
	if err := checkMain(r, g.Extensions()); err != nil {
		return Plan{}, err
	}
	m := goRuntimeRE.FindStringSubmatch(r.Runtime.ID)
	if m == nil {
		return Plan{}, fmt.Errorf("runtime %q is not a Go version such as golang:1.22", r.Runtime.ID)
	}
	minor, _ := strconv.Atoi(m[1])
	if minor < 16 {
		return Plan{}, fmt.Errorf("Go 1.%d is too old, 1.16 is the first that works here", minor)
	}
	with := []string{}
	for _, w := range r.With {
		name, q, ok := strings.Cut(w, "@")
		if !ok {
			q = "latest"
		}
		if err := g.CheckName(name); err != nil {
			return Plan{}, err
		}
		if len(q) > 100 || !goQueryRE.MatchString(q) {
			return Plan{}, fmt.Errorf("%q: %q is not a version, like v1.2.3", w, q)
		}
		if name == r.Package {
			return Plan{}, fmt.Errorf("%s is the module under test already", name)
		}
		with = append(with, name+"@"+q)
	}
	before := ""
	if !r.Before.IsZero() {
		b := r.Before
		if b.Before(r.Release.Published) {
			b = r.Release.Published
		}
		before = b.UTC().Format(time.RFC3339)
	}
	req, err := json.Marshal(map[string]any{"Name": r.Package, "Version": r.Release.Version, "Before": before, "With": with})
	if err != nil {
		return Plan{}, err
	}
	// All .go files next to the main one are its package. Naming them, unlike
	// naming the directory, also takes a file called poc_windows.go.
	files := []string{"./" + r.Main}
	for f := range r.ReproFiles {
		if f != r.Main && path.Dir(f) == path.Dir(r.Main) && strings.HasSuffix(f, ".go") && !strings.HasSuffix(f, "_test.go") {
			files = append(files, "./"+f)
		}
	}
	slices.Sort(files[1:])
	ldflags := "-w"
	if minor >= 23 { // old modules reach into the standard library
		ldflags += " -checklinkname=0"
	}
	env := func(more ...string) map[string]string {
		e := map[string]string{"GOTOOLCHAIN": "local", "GOTELEMETRY": "off", "GOENV": "off", "GOWORK": "off", "GO111MODULE": "on", "GOPATH": "/tmp/go"}
		for i := 0; i < len(more); i += 2 {
			e[more[i]] = more[i+1]
		}
		return e
	}
	offline := []string{"GOMODCACHE", "/work/mod", "GOCACHE", "/work/gocache", "GOPROXY", "off", "GOSUMDB", "off"}
	cache := "/cache/build-1." + m[1]
	return Plan{
		Files: map[string][]byte{
			"build/request.json": req, "build/fetch.go": gomodFetchGo, "build/warm.go": gomodWarmGo, "build/run.sh": gomodRunSH,
			// Dependencies often need a later release of the module that needs
			// them. The replacement keeps the tested one all the same.
			"go.mod": fmt.Appendf(nil, "module whichver\n\ngo 1.%d\n\nreplace %s => %[2]s %s\n", minor, r.Package, r.Release.Version),
		},
		Steps: []Step{{
			Name: "install", Network: true, Dir: "/tmp", Env: env("GOCACHE", cache),
			Argv: []string{"/bin/sh", "-c", "go=/usr/local/go/bin/go; $go build -gcflags=all=-dwarf=false -ldflags=-w -o /tmp/warm /work/build/warm.go && $go build -gcflags=all=-dwarf=false -ldflags=-w -o /tmp/fetch /work/build/fetch.go && " +
				"mkdir -p /work/gocache && cp -r " + cache + "/. /work/gocache && exec /tmp/fetch"},
		}, {
			Name: "build", Env: env(offline...), Timeout: 15 * time.Minute,
			// Compiling fills the cache. Packages that do not compile are left for
			// the reproducer to notice: it may not need them.
			Argv: []string{"/bin/sh", "-c", `go build -gcflags=all=-dwarf=false -p 2 "$1/..." || true`, "sh", r.Package},
		}},
		RunFiles: r.ReproFiles,
		Run: Step{
			Name: "run", Dir: "/work/repro", Env: env(offline...),
			Argv: append([]string{"/bin/sh", "/work/build/run.sh", ldflags}, files...),
		},
	}, nil
}

func (gomod) Template(pkg string) string {
	name := path.Base(pkg)
	if regexp.MustCompile(`^v[0-9]+$`).MatchString(name) {
		name = path.Base(path.Dir(pkg))
	}
	name, _, _ = strings.Cut(strings.ReplaceAll(name, "-", ""), ".")
	return fmt.Sprintf(`// whichver: package = go:%s
//
// Runs once for every release of the module, each time in a container without
// network. Print one line that says what you saw:
//
//   whichver: affected      the problem is there
//   whichver: unaffected    the same call works as it should
//
// A panic, a script that does not compile or no such line counts as unknown, so
// do not guess. If releases without the feature exist, say how the compiler
// complains about them:
//
//   whichver: absent-if = stderr~undefined: %s\.TheFunction

package main

import (
	"fmt"

	%s %q
)

func main() {
	if %s.TheFunction("the input that triggers the problem") == "the wrong answer" {
		fmt.Println("whichver: affected")
	} else {
		fmt.Println("whichver: unaffected")
	}
}
`, pkg, name, name, pkg, name)
}
