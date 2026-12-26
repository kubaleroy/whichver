package ecosystem

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

func init() { Register(npm{}) }

type npm struct{}

const (
	npmRegistry = "https://registry.npmjs.org/"
	// npmInstaller has an npm (11.10 or later) that can refuse git
	// dependencies. Without that, "prepare" scripts of a git dependency run
	// even with --ignore-scripts.
	npmInstaller   = "node:24-slim"
	npmMaxDocument = 512 << 20
)

//go:embed npm_build.js
var npmBuildJS []byte

func (npm) Name() string           { return "npm" }
func (npm) OSVName() string        { return "npm" }
func (npm) Scheme() version.Scheme { return version.SemVer() }
func (npm) Extensions() []string   { return []string{".js", ".cjs", ".mjs", ".ts", ".mts", ".cts"} }

func (npm) Purl(pkg string) string {
	return "pkg:npm/" + strings.Replace(pkg, "@", "%40", 1)
}

var (
	npmNameRE = regexp.MustCompile(`^(?:@[A-Za-z0-9~][A-Za-z0-9._~-]*/)?[A-Za-z0-9~][A-Za-z0-9._~-]*$`)
	// npm takes a name or version that ends like an archive for a file.
	npmArchiveRE = regexp.MustCompile(`(?i)\.(?:tgz|tar|tar.gz)$`)
	npmRangeRE   = regexp.MustCompile(`^[A-Za-z0-9.^~<>=*|+ -]+$`)
)

func (npm) CheckName(pkg string) error {
	if len(pkg) > 214 || !npmNameRE.MatchString(pkg) || npmArchiveRE.MatchString(pkg) ||
		strings.EqualFold(pkg, "node_modules") || strings.EqualFold(pkg, "favicon.ico") {
		return fmt.Errorf("%q is not a valid npm package name", pkg)
	}
	return nil
}

// npmManifest is the part of a version's package.json that matters here. The
// registry holds every kind of malformed old manifest, so nothing is assumed
// about the types.
type npmManifest struct {
	Engines      json.RawMessage `json:"engines"`
	Scripts      json.RawMessage `json:"scripts"`
	Dependencies json.RawMessage `json:"dependencies"`
	Optional     json.RawMessage `json:"optionalDependencies"`
	Peer         json.RawMessage `json:"peerDependencies"`
	Gypfile      json.RawMessage `json:"gypfile"`
}

func (npm) Releases(ctx context.Context, c *http.Client, pkg string) ([]model.Release, error) {
	if err := (npm{}).CheckName(pkg); err != nil {
		return nil, err
	}
	body, err := registryGet(ctx, c, npmRegistry+url.PathEscape(pkg), "application/json", "npm", pkg)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	rels, err := npmParse(io.LimitReader(body, npmMaxDocument))
	if err != nil {
		return nil, fmt.Errorf("cannot read the npm registry's answer for %s: %w", pkg, err)
	}
	return rels, nil
}

// npmParse reads a packument piece by piece: some have tens of megabytes.
func npmParse(r io.Reader) ([]model.Release, error) {
	dec := json.NewDecoder(r)
	var rels []model.Release
	times := map[string]time.Time{}
	err := eachMember(dec, func(key string) error {
		switch key {
		case "versions":
			return eachMember(dec, func(v string) error {
				var m npmManifest
				if err := dec.Decode(&m); err != nil {
					var bad *json.UnmarshalTypeError
					if !errors.As(err, &bad) {
						return err
					}
				}
				s := version.SemVer()
				if s.Valid(v) && !npmArchiveRE.MatchString(v) {
					rels = append(rels, model.Release{Version: v, Prerelease: s.Prerelease(v), Meta: npmMeta(m)})
				}
				return nil
			})
		case "time":
			return eachMember(dec, func(v string) error {
				var raw json.RawMessage
				if err := dec.Decode(&raw); err != nil {
					return err
				}
				var t time.Time
				if json.Unmarshal(raw, &t) == nil {
					times[v] = t
				}
				return nil
			})
		}
		var skip json.RawMessage
		return dec.Decode(&skip)
	})
	if err != nil {
		return nil, err
	}
	for i := range rels {
		rels[i].Published = times[rels[i].Version]
	}
	return rels, nil
}

// eachMember calls f for every key of the JSON object that comes next; f must
// consume the value. A null or a value of another type counts as empty.
func eachMember(dec *json.Decoder, f func(key string) error) error {
	t, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := t.(json.Delim); !ok {
		return nil
	} else if d != '{' {
		return errors.New("unexpected list")
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return err
		}
		if err := f(k.(string)); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}

// npmNativeTools are dependencies that only packages with compiled parts have.
var npmNativeTools = []string{
	"nan", "bindings", "node-gyp", "node-gyp-build", "node-addon-api", "node-pre-gyp", "@mapbox/node-pre-gyp",
	"prebuild", "prebuild-install", "prebuildify", "cmake-js",
}

// npmNativePackages are common native packages: having one as a dependency
// means that a compiler is needed.
var npmNativePackages = []string{
	"bcrypt", "better-sqlite3", "bignum", "bufferutil", "canvas", "ffi", "hiredis", "iconv", "leveldown",
	"libxmljs", "microtime", "node-expat", "node-sass", "ref", "sqlite3", "utf-8-validate", "zeromq",
}

func npmMeta(m npmManifest) map[string]string {
	object := func(raw json.RawMessage) (o map[string]json.RawMessage) {
		json.Unmarshal(raw, &o)
		return o
	}
	meta := map[string]string{}
	var node string
	if json.Unmarshal(object(m.Engines)["node"], &node) == nil && node != "" && len(node) < 200 {
		meta["node"] = node
	}
	deps := object(m.Dependencies)
	if len(deps)+len(object(m.Optional))+len(object(m.Peer)) > 0 {
		meta["deps"] = "1"
	}
	scripts := object(m.Scripts)
	native := string(m.Gypfile) == "true"
	for _, k := range []string{"preinstall", "install", "postinstall"} {
		var s string
		if json.Unmarshal(scripts[k], &s) != nil || s == "" {
			continue
		}
		meta["scripts"] = "1"
		native = native || strings.Contains(s, "gyp") || strings.Contains(s, "prebuild") ||
			strings.Contains(s, "node-waf") || strings.Contains(s, "make")
	}
	for _, k := range npmNativeTools {
		if _, ok := deps[k]; ok && meta["scripts"] != "" {
			native = true
		}
	}
	for _, k := range npmNativePackages {
		if _, ok := deps[k]; ok {
			native = true
		}
	}
	if native {
		meta["scripts"], meta["native"] = "1", "1"
	}
	return meta
}

// nodes are the Node.js lines in use here, oldest first, with the last version
// of each (or a recent one) and the day it became the usual choice.
var nodes = []struct {
	major, minor int
	since        string
}{
	{0, 10, "2010-01-01"}, {4, 9, "2015-10-01"}, {6, 17, "2016-10-18"}, {10, 24, "2018-10-30"},
	{14, 21, "2020-10-27"}, {18, 20, "2022-10-25"}, {22, 20, "2024-10-29"}, {24, 11, "2025-10-28"}, {26, 5, "2026-10-28"},
}

const npmModern = 24

func nodeRuntime(major int) Runtime {
	tag := strconv.Itoa(major)
	if major == 0 {
		tag = "0.10"
	}
	return Runtime{ID: "node" + tag, Image: "node:" + tag + "-slim"}
}

// Runtimes tries current Node.js first, because most pure JavaScript still
// runs there and one image serves many releases. Releases with compiled parts
// need the Node.js of their time.
func (npm) Runtimes(r model.Release) []Runtime {
	era := 0
	date := r.Published.Format(time.DateOnly)
	if r.Published.IsZero() {
		era = 3
	}
	for i, n := range nodes {
		if !r.Published.IsZero() && n.since <= date {
			era = i
		}
	}
	modern := slices.IndexFunc(nodes, func(n struct {
		major, minor int
		since        string
	}) bool {
		return n.major == npmModern
	})
	var order []int
	add := func(is ...int) {
		for _, i := range is {
			if i >= 0 && i < len(nodes) && !slices.Contains(order, i) {
				order = append(order, i)
			}
		}
	}
	switch {
	case r.Meta["native"] != "":
		add(era, era+1, modern)
	case era < 3:
		// Node.js 10 is the last one that runs code of the 0.x days unchanged.
		add(modern, 3, max(era, 1))
	default:
		add(modern, era, era-1)
	}
	if want := r.Meta["node"]; want != "" {
		// Runtimes the author asked for go first; the others stay as a fallback,
		// since old upper limits were mostly guesses.
		ok := func(i int) bool { return nodeSatisfies(want, nodes[i].major, nodes[i].minor) }
		if !slices.ContainsFunc(order, ok) {
			for i := len(nodes) - 1; i >= 0; i-- {
				if ok(i) {
					order = append([]int{i}, order...)
					break
				}
			}
		}
		slices.SortStableFunc(order, func(a, b int) int {
			switch {
			case ok(a) == ok(b):
				return 0
			case ok(a):
				return -1
			}
			return 1
		})
	}
	var out []Runtime
	for _, i := range order[:min(3, len(order))] {
		out = append(out, nodeRuntime(nodes[i].major))
	}
	return out
}

var npmHyphenRE = regexp.MustCompile(`(\S+)\s+-\s+(\S+)`)

var npmCompRE = regexp.MustCompile(`(>=|<=|>|<|=|\^|~>?)?\s*v?(\d{1,6}|[xX*])(?:\.(\d{1,6}|[xX*]))?(?:\.(\d{1,6}|[xX*]))?[\w.+-]*`)

// nodeSatisfies is a rough npm range check, good enough to order runtimes. The
// patch level counts as very high.
func nodeSatisfies(rng string, major, minor int) bool {
	const patch = 999
	have := [3]int{major, minor, patch}
	cmp := func(b [3]int) int { return slices.Compare(have[:], b[:]) }
	for _, alt := range strings.Split(rng, "||") {
		alt = npmHyphenRE.ReplaceAllString(alt, ">=$1 <=$2")
		ok, any := true, false
		for _, m := range npmCompRE.FindAllStringSubmatch(alt, -1) {
			any = true
			var v [3]int
			known := 0
			for i := range v {
				n, err := strconv.Atoi(m[i+2])
				if err != nil {
					break
				}
				v[i] = n
				known++
			}
			if known == 0 {
				continue // "*"
			}
			next := func(at int) [3]int { // the first version after the given part
				n := v
				n[at]++
				for i := at + 1; i < 3; i++ {
					n[i] = 0
				}
				return n
			}
			switch m[1] {
			case ">=":
				ok = ok && cmp(v) >= 0
			case ">":
				ok = ok && cmp(next(known-1)) >= 0
			case "<":
				ok = ok && cmp(v) < 0
			case "<=":
				ok = ok && cmp(next(known-1)) < 0
			case "^":
				at := 0
				for at < known-1 && v[at] == 0 {
					at++
				}
				ok = ok && cmp(v) >= 0 && cmp(next(at)) < 0
			case "~", "~>":
				ok = ok && cmp(v) >= 0 && cmp(next(min(known-1, 1))) < 0
			default:
				ok = ok && cmp(v) >= 0 && cmp(next(known-1)) < 0
			}
		}
		if ok && (any || strings.TrimSpace(alt) == "") {
			return true
		}
	}
	return false
}

// npmInstallSH installs what package.json asks for; its first argument is the
// cut-off date. Peer dependency conflicts are common between packages of one
// period, so they get a second, lenient try. The dates of the registry's first
// years are partly wrong; if no version is old enough, any one will do.
const npmInstallSH = `set -u
before=$1; shift
npm install $before "$@" 2>/tmp/err && exit 0
if grep -qE 'ENOVERSIONS|ETARGET' /tmp/err; then
  before=
  npm install "$@" 2>/tmp/err && exit 0
fi
if grep -q ERESOLVE /tmp/err; then npm install $before --force "$@"; exit; fi
cat /tmp/err >&2
exit 1`

func (npm) Plan(r Request) (Plan, error) {
	if err := (npm{}).CheckName(r.Package); err != nil {
		return Plan{}, err
	}
	if v := r.Release.Version; !version.SemVer().Valid(v) || npmArchiveRE.MatchString(v) {
		return Plan{}, fmt.Errorf("%q is not a valid npm version", v)
	}
	if err := checkMain(r, (npm{}).Extensions()); err != nil {
		return Plan{}, err
	}
	deps := map[string]string{r.Package: r.Release.Version}
	for _, w := range r.With {
		name, spec, err := npmWith(w)
		if err != nil {
			return Plan{}, err
		}
		if _, dup := deps[name]; dup {
			return Plan{}, fmt.Errorf("%s is asked for twice", name)
		}
		deps[name] = spec
	}
	pkg, err := json.MarshalIndent(map[string]any{
		"name": "whichver-sandbox", "version": "0.0.0", "private": true, "dependencies": deps,
	}, "", "  ")
	if err != nil {
		return Plan{}, err
	}
	argv := []string{"/bin/sh", "-c", npmInstallSH, "sh", "",
		"--ignore-scripts", "--no-audit", "--no-fund", "--no-progress", "--loglevel=error",
		"--allow-git=none", "--allow-remote=none", "--allow-file=none", "--allow-directory=none", "--engine-strict=false",
		"--registry=" + npmRegistry, "--cache=/cache/npm", "--git=/bin/false", "--script-shell=/bin/false"}
	if !r.Before.IsZero() {
		before := r.Before
		if before.Before(r.Release.Published) {
			before = r.Release.Published
		}
		argv[4] = "--before=" + before.UTC().Add(time.Millisecond).Format("2006-01-02T15:04:05.000Z")
	}
	p := Plan{
		Files: map[string][]byte{"package.json": pkg},
		Steps: []Step{{
			Name: "install", Image: npmInstaller, Argv: argv, Network: true,
			Env: map[string]string{"npm_config_update_notifier": "false"},
		}},
		RunFiles: r.ReproFiles,
		Run:      Step{Name: "run", Dir: "/work/repro", Argv: nodeArgv(r)},
	}
	if meta := r.Release.Meta; meta["deps"] != "" || meta["scripts"] != "" || len(r.With) > 0 {
		s := Step{
			Name: "build", Argv: []string{"node", "/work/whichver-build.js"},
			Env: map[string]string{"npm_config_nodedir": "/usr/local", "npm_config_update_notifier": "false",
				"npm_config_audit": "false", "npm_config_offline": "true", "npm_config_cache": "/tmp/npm", "npm_config_jobs": "2",
				"npm_config_build_from_source": "true"},
			Timeout: 10 * time.Minute,
		}
		if meta["native"] != "" {
			// The full image has the compilers.
			s.Image = strings.TrimSuffix(r.Runtime.Image, "-slim")
		}
		p.Files["whichver-build.js"] = npmBuildJS
		p.Steps = append(p.Steps, s)
	}
	return p, nil
}

func nodeArgv(r Request) []string {
	major, _ := strconv.Atoi(strings.TrimPrefix(r.Runtime.ID, "node"))
	argv := []string{"node"}
	switch ext := path.Ext(r.Main); {
	case ext == ".mjs" && major >= 8 && major < 14:
		argv = append(argv, "--experimental-modules")
	case strings.HasSuffix(ext, "ts") && major < 22:
		return []string{"node", "-e", `console.error("error: TypeScript reproducers need Node.js 22 or later"); process.exit(1)`}
	}
	return append(argv, "/work/repro/"+r.Main)
}

// npmWith splits an extra dependency, "name" or "name@range".
func npmWith(w string) (name, spec string, err error) {
	name, spec = w, "*"
	if i := strings.LastIndexByte(w, '@'); i > 0 {
		name, spec = w[:i], w[i+1:]
	}
	if err := (npm{}).CheckName(name); err != nil {
		return "", "", err
	}
	if len(spec) > 200 || !npmRangeRE.MatchString(spec) || npmArchiveRE.MatchString(spec) || strings.HasPrefix(spec, ".") {
		return "", "", fmt.Errorf("%q: %q is not a version, range or tag (links and files are not allowed)", w, spec)
	}
	return name, spec, nil
}

func (npm) Template(pkg string) string {
	return fmt.Sprintf(`// whichver: package = npm:%s
//
// Runs once for every release of the package, each time in a container without
// network. Print one line that says what you saw:
//
//   whichver: affected      the problem is there
//   whichver: unaffected    the same call works as it should
//   whichver: absent        this release does not have the feature yet
//
// A crash or no such line counts as unknown, so do not guess.
const pkg = require(%s);

if (typeof pkg.theFunction !== "function") {
  console.log("whichver: absent theFunction is not there");
  process.exit(0);
}

const result = pkg.theFunction("the input that triggers the problem");
console.log(result === "the wrong answer" ? "whichver: affected" : "whichver: unaffected");
`, pkg, strconv.Quote(pkg))
}
