package ecosystem

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

func init() {
	Register(cargo{})
	registry["crates"] = cargo{} // another common prefix
}

type cargo struct{}

// cargoInstaller resolves and downloads: it has a recent Cargo and a Python.
const cargoInstaller = "rust:1.100"

var (
	//go:embed cargo_fetch.py
	cargoFetchPy []byte
	//go:embed cargo_rustc.sh
	cargoRustcSH []byte
	//go:embed cargo_run.sh
	cargoRunSH []byte
)

func (cargo) Name() string           { return "cargo" }
func (cargo) OSVName() string        { return "crates.io" }
func (cargo) Scheme() version.Scheme { return version.SemVer() }
func (cargo) Extensions() []string   { return []string{".rs"} }
func (cargo) Purl(pkg string) string { return "pkg:cargo/" + pkg }

var (
	cargoNameRE    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
	cargoVersionRE = regexp.MustCompile(`^[0-9A-Za-z.+-]+$`)
	cargoReqRE     = regexp.MustCompile(`^(?:\^|~|=|>=|<=|>|<)?\s?[0-9]+(?:\.[0-9*]+){0,2}(?:-[0-9A-Za-z.-]+)?$`)
	cargoFeatureRE = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_+.-]*$`)
)

func (cargo) CheckName(pkg string) error {
	if !cargoNameRE.MatchString(pkg) {
		return fmt.Errorf("%q is not a valid crate name", pkg)
	}
	return nil
}

func (cargo) Releases(ctx context.Context, c *http.Client, pkg string) ([]model.Release, error) {
	if err := (cargo{}).CheckName(pkg); err != nil {
		return nil, err
	}
	low := strings.ToLower(pkg)
	dir := low[:min(2, len(low))] + "/" + low[min(2, len(low)):min(4, len(low))]
	switch len(low) {
	case 1, 2:
		dir = strconv.Itoa(len(low))
	case 3:
		dir = "3/" + low[:1]
	}
	body, err := registryGet(ctx, c, "https://index.crates.io/"+dir+"/"+low, "text/plain", "crates.io", pkg)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	rels, err := cargoParse(io.LimitReader(body, 256<<20))
	if err != nil {
		return nil, fmt.Errorf("cannot read the answer of crates.io for %s: %w", pkg, err)
	}
	return rels, nil
}

// cargoParse reads the index file of a crate: one JSON object for each version.
func cargoParse(r io.Reader) ([]model.Release, error) {
	s := version.SemVer()
	var rels []model.Release
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		var v struct {
			Name, Vers  string
			Yanked      bool
			Pubtime     time.Time
			RustVersion string `json:"rust_version"`
		}
		if json.Unmarshal(sc.Bytes(), &v) != nil || !s.Valid(v.Vers) || (cargo{}).CheckName(v.Name) != nil {
			continue
		}
		// The registry ignores case and "-" or "_", Cargo does not.
		rels = append(rels, model.Release{Version: v.Vers, Published: v.Pubtime, Prerelease: s.Prerelease(v.Vers), Yanked: v.Yanked,
			Meta: map[string]string{"name": v.Name, "rust": v.RustVersion}})
	}
	return rels, sc.Err()
}

// rusts are the Rust versions in use, newest first, with the day from which
// they are too old. Rust promises that code keeps compiling, but some type
// inference and future-incompatible errors broke old dependencies (in 1.80
// most of all).
var rusts = []struct {
	minor int
	until string
}{{100, ""}, {75, "2024-12-01"}, {40, "2020-06-01"}}

func (cargo) Runtimes(r model.Release) []Runtime {
	want := 0
	if p := strings.Split(r.Meta["rust"], "."); len(p) > 1 && p[0] == "1" {
		want, _ = strconv.Atoi(p[1])
	}
	var out []Runtime
	for i, x := range rusts {
		if i > 0 && (x.minor < want || !r.Published.IsZero() && r.Published.Format(time.DateOnly) > x.until) {
			continue
		}
		v := "1." + strconv.Itoa(x.minor)
		out = append(out, Runtime{ID: "rust" + v, Image: "rust:" + v})
	}
	return out
}

var cargoRuntimeRE = regexp.MustCompile(`^(?:docker\.io/library/)?rust:?1\.([0-9]{1,4})`)

func (cargo) Plan(r Request) (Plan, error) {
	if err := (cargo{}).CheckName(r.Package); err != nil {
		return Plan{}, err
	}
	if v := r.Release.Version; !version.SemVer().Valid(v) || !cargoVersionRE.MatchString(v) {
		return Plan{}, fmt.Errorf("%q is not a valid crate version", v)
	}
	if err := checkMain(r, (cargo{}).Extensions()); err != nil {
		return Plan{}, err
	}
	m := cargoRuntimeRE.FindStringSubmatch(r.Runtime.ID)
	if m == nil {
		return Plan{}, fmt.Errorf("runtime %q is not a Rust version such as rust:1.75", r.Runtime.ID)
	}
	minor, _ := strconv.Atoi(m[1])
	name := r.Package
	if n := r.Release.Meta["name"]; n != "" && (cargo{}).CheckName(n) == nil {
		name = n
	}
	// The part of a version after "+" may not be in a requirement.
	exact, _, _ := strings.Cut(r.Release.Version, "+")
	deps := []cargoDep{{name: name, req: "=" + exact}}
	for _, w := range r.With {
		d, err := cargoWith(w)
		if err != nil {
			return Plan{}, err
		}
		if d.name == name { // to turn on features
			if d.req != "*" {
				return Plan{}, fmt.Errorf("%s is the package under test, so its version cannot be set", name)
			}
			deps[0].features = append(deps[0].features, d.features...)
			continue
		}
		for _, o := range deps {
			if o.name == d.name {
				return Plan{}, fmt.Errorf("%s is asked for twice", d.name)
			}
		}
		deps = append(deps, d)
	}
	edition := "2021"
	if minor < 56 {
		edition = "2018"
	}
	var toml strings.Builder
	// rust-version makes Cargo prefer dependencies, and write a lock file, that
	// this Rust understands. Cargo older than that ignores it.
	fmt.Fprintf(&toml, "[package]\nname = \"whichver_main\"\nversion = \"0.0.0\"\nedition = %q\nrust-version = \"1.%d\"\n\n"+
		"[profile.dev]\ndebug = false\nincremental = false\n\n[dependencies]\n", edition, minor)
	for _, d := range deps {
		f, err := json.Marshal(append([]string{}, d.features...))
		if err != nil {
			return Plan{}, err
		}
		fmt.Fprintf(&toml, "%s = { version = %q, features = %s }\n", d.name, d.req, f)
	}
	before := ""
	if !r.Before.IsZero() {
		b := r.Before
		if b.Before(r.Release.Published) {
			b = r.Release.Published
		}
		before = b.UTC().Format(time.RFC3339)
	}
	req, err := json.Marshal(map[string]any{"name": name, "version": r.Release.Version, "cpu": gemCPU(), "before": before})
	if err != nil {
		return Plan{}, err
	}
	return Plan{
		Files: map[string][]byte{
			"build/request.json": req, "build/cargo_fetch.py": cargoFetchPy,
			"build/cargo_rustc.sh": cargoRustcSH, "build/cargo_run.sh": cargoRunSH,
			"project/Cargo.toml":  []byte(toml.String()),
			"project/src/main.rs": []byte("fn main() {}\n"),
			"cargo/config":        []byte("[source.crates-io]\nreplace-with = \"vendored\"\n[source.vendored]\ndirectory = \"/work/vendor\"\n"),
		},
		Steps: []Step{{
			Name: "install", Image: cargoInstaller, Network: true, Dir: "/tmp",
			Argv: []string{"/usr/bin/python3", "-I", "/work/build/cargo_fetch.py"},
		}, {
			Name: "build", Dir: "/work/project", Timeout: 15 * time.Minute,
			Env: map[string]string{"CARGO_HOME": "/work/cargo", "CARGO_TARGET_DIR": "/work/target", "RUSTC_WRAPPER": "/tmp/rustc.sh",
				"CARGO_NET_OFFLINE": "true", "CARGO_TERM_COLOR": "never"},
			// Files of the plan are not executable, hence the copy.
			Argv: []string{"/bin/sh", "-c", "cp /work/build/cargo_rustc.sh /tmp/rustc.sh && chmod 755 /tmp/rustc.sh && " +
				"cargo build --offline -j 2 && rm -rf /work/target/debug/incremental && " +
				"find /work/vendor -name '*.rs' -delete"},
		}},
		RunFiles: r.ReproFiles,
		Run: Step{
			Name: "run", Dir: "/work/repro", Env: map[string]string{"CARGO_HOME": "/tmp/cargo"},
			Argv: []string{"/bin/sh", "/work/build/cargo_run.sh", "/work/repro/" + r.Main, edition},
		},
	}, nil
}

type cargoDep struct {
	name, req string
	features  []string
}

// cargoWith reads "name", "name@requirement" and, as in Cargo's --features,
// "name/feature,feature" or "name@requirement/feature".
func cargoWith(w string) (cargoDep, error) {
	bad := func() (cargoDep, error) {
		return cargoDep{}, fmt.Errorf("%q is not a crate with an optional version and features, like serde@1.0/derive", w)
	}
	spec, features, hasFeatures := strings.Cut(w, "/")
	name, req, hasReq := strings.Cut(spec, "@")
	if !hasReq {
		req = "*"
	}
	d := cargoDep{name: name, req: req}
	if (cargo{}).CheckName(name) != nil || hasReq && (len(req) > 100 || !cargoReqRE.MatchString(req)) {
		return bad()
	}
	if hasFeatures {
		for _, f := range strings.Split(features, ",") {
			if len(f) > 100 || !cargoFeatureRE.MatchString(f) {
				return bad()
			}
			d.features = append(d.features, f)
		}
	}
	return d, nil
}

func (cargo) Template(pkg string) string {
	return fmt.Sprintf(`// whichver: package = cargo:%s
//
// Runs once for every release of the crate, each time in a container without
// network. Print one line that says what you saw:
//
//   whichver: affected      the problem is there
//   whichver: unaffected    the same call works as it should
//
// A panic, a script that does not compile or no such line counts as unknown, so
// do not guess. If releases without the feature exist, say how the compiler
// complains about them:
//
//   whichver: absent-if = stderr~cannot find function .the_function.
//
// Features are turned on like this:
//
//   whichver: with = %s/feature

fn main() {
    let result = %s::the_function("the input that triggers the problem");
    if result == "the wrong answer" {
        println!("whichver: affected");
    } else {
        println!("whichver: unaffected");
    }
}
`, pkg, pkg, strings.ReplaceAll(pkg, "-", "_"))
}
