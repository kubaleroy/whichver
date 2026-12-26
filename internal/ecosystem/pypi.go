package ecosystem

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

func init() { Register(pypi{}) }

type pypi struct{}

const (
	// pypiInstaller has uv, which can resolve for any Python and any date, and
	// a Python of its own for pypi_fetch.py. Astral publishes the same image at
	// ghcr.io/astral-sh/uv.
	pypiInstaller   = "docker.io/astral/uv:python3.12-bookworm-slim"
	pypiMaxDocument = 256 << 20
)

var (
	//go:embed pypi_fetch.py
	pypiFetchPy []byte
	//go:embed pypi_build.py
	pypiBuildPy []byte
	//go:embed pypi_site.py
	pypiSitePy []byte
)

func (pypi) Name() string           { return "pypi" }
func (pypi) OSVName() string        { return "PyPI" }
func (pypi) Scheme() version.Scheme { return version.PEP440() }
func (pypi) Extensions() []string   { return []string{".py"} }
func (pypi) Purl(pkg string) string { return "pkg:pypi/" + pypiNormalize(pkg) }

var (
	pypiNameRE = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?$`)
	pypiSepRE  = regexp.MustCompile(`[-_.]+`)
	pypiWithRE = regexp.MustCompile(`^([A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?)` + // name
		`(?:\[[A-Za-z0-9._-]+(?:\s*,\s*[A-Za-z0-9._-]+)*\])?` + // extras
		`(?:\s*(?:==|!=|~=|<=|>=|<|>)\s*[A-Za-z0-9.*+!_-]+(?:\s*,\s*(?:==|!=|~=|<=|>=|<|>)\s*[A-Za-z0-9.*+!_-]+)*)?$`)
	pypiVersionRE = regexp.MustCompile(`^[A-Za-z0-9.+!_-]+$`)
)

func pypiNormalize(s string) string {
	return strings.ToLower(pypiSepRE.ReplaceAllString(s, "-"))
}

func (pypi) CheckName(pkg string) error {
	if len(pkg) > 200 || !pypiNameRE.MatchString(pkg) {
		return fmt.Errorf("%q is not a valid PyPI package name", pkg)
	}
	return nil
}

type pypiFile struct {
	Filename       string    `json:"filename"`
	PackageType    string    `json:"packagetype"`
	RequiresPython string    `json:"requires_python"`
	Uploaded       time.Time `json:"upload_time_iso_8601"`
	Yanked         bool      `json:"yanked"`
}

func (pypi) Releases(ctx context.Context, c *http.Client, pkg string) ([]model.Release, error) {
	if err := (pypi{}).CheckName(pkg); err != nil {
		return nil, err
	}
	body, err := registryGet(ctx, c, "https://pypi.org/pypi/"+pypiNormalize(pkg)+"/json", "application/json", "PyPI", pkg)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	rels, err := pypiParse(io.LimitReader(body, pypiMaxDocument))
	if err != nil {
		return nil, fmt.Errorf("cannot read PyPI's answer for %s: %w", pkg, err)
	}
	return rels, nil
}

func pypiParse(r io.Reader) ([]model.Release, error) {
	dec := json.NewDecoder(r)
	var rels []model.Release
	native := false
	err := eachMember(dec, func(key string) error {
		if key != "releases" {
			var skip json.RawMessage
			return dec.Decode(&skip)
		}
		return eachMember(dec, func(v string) error {
			var files []pypiFile
			if err := dec.Decode(&files); err != nil {
				var bad *json.UnmarshalTypeError
				if !errors.As(err, &bad) {
					return err
				}
			}
			s := version.PEP440()
			// Releases without files were only announced, or their files were deleted.
			if len(files) == 0 || !s.Valid(v) || !pypiVersionRE.MatchString(v) {
				return nil
			}
			rel := model.Release{Version: v, Prerelease: s.Prerelease(v), Yanked: true, Meta: map[string]string{}}
			var tags []string
			for _, f := range files {
				if !f.Uploaded.IsZero() && (rel.Published.IsZero() || f.Uploaded.Before(rel.Published)) {
					rel.Published = f.Uploaded
				}
				rel.Yanked = rel.Yanked && f.Yanked
				if f.RequiresPython != "" {
					rel.Meta["requires_python"] = f.RequiresPython
				}
				name := strings.ToLower(f.Filename)
				switch {
				case strings.HasSuffix(name, ".whl"):
					p := strings.Split(strings.TrimSuffix(name, ".whl"), "-")
					if len(p) < 5 {
						continue
					}
					p = p[len(p)-3:]
					native = native || p[1] != "none"
					if pypiLinux(p[2]) {
						tags = append(tags, p[0]+"-"+p[1])
					}
					rel.Meta["wheel"] = "1"
				case f.PackageType == "sdist":
					rel.Meta["sdist"] = "1"
				}
			}
			slices.Sort(tags)
			rel.Meta["tags"] = strings.Join(slices.Compact(tags), " ")
			rels = append(rels, rel)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	if native {
		// Compiled wheels for some releases mean that the source of the others
		// needs a compiler too.
		for _, r := range rels {
			r.Meta["native"] = "1"
		}
	}
	return rels, nil
}

// pypiLinux reports whether a wheel's platform tag fits a glibc container here.
func pypiLinux(platforms string) bool {
	arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
	for _, p := range strings.Split(platforms, ".") {
		if p == "any" || (strings.HasPrefix(p, "manylinux") || strings.HasPrefix(p, "linux")) && strings.HasSuffix(p, "_"+arch) {
			return true
		}
	}
	return false
}

// pythons are the Python 3 minor versions in use here, with the day from which
// most packages worked on them, some months after their release.
var pythons = []struct {
	minor int
	since string
}{
	{6, ""}, {7, "2018-12-01"}, {8, "2020-03-01"}, {9, "2021-03-01"}, {10, "2022-03-01"},
	{11, "2023-03-01"}, {12, "2024-05-01"}, {13, "2025-04-01"}, {14, "2026-05-01"},
}

// py2End is when new releases stopped working on Python 2 for the most part.
const py2End = "2021-06-01"

func pythonRuntime(v string, full bool) Runtime {
	if full {
		return Runtime{ID: "python" + v + "-full", Image: "python:" + v}
	}
	return Runtime{ID: "python" + v, Image: "python:" + v + "-slim"}
}

// Runtimes prefers the Python 3 of the release's time, since reproducers are
// mostly written for Python 3, then Python 2.7 for old releases.
func (pypi) Runtimes(r model.Release) []Runtime {
	date := r.Published.Format(time.DateOnly)
	if r.Published.IsZero() {
		date = "2020-01-01"
	}
	era := 0
	for i, p := range pythons {
		if p.since <= date {
			era = i
		}
	}
	sdist, native := r.Meta["sdist"] != "", r.Meta["native"] != ""
	tags := strings.Fields(r.Meta["tags"])
	type choice struct {
		v     string
		wheel bool
	}
	pick := func(major, minor int) (c choice, ok bool) {
		c.v = fmt.Sprintf("%d.%d", major, minor)
		if !pythonAllowed(r.Meta["requires_python"], major, minor) {
			return c, false
		}
		c.wheel = slices.ContainsFunc(tags, func(t string) bool { return wheelFits(t, major, minor) })
		return c, c.wheel || sdist
	}
	var three, order []choice
	// Nearest to the release's time first, older before newer.
	for d := range len(pythons) {
		for _, i := range []int{era - d, era + d} {
			if i < 0 || i >= len(pythons) || d == 0 && i != era || d == 0 && len(three) > 0 {
				continue
			}
			if c, ok := pick(3, pythons[i].minor); ok {
				three = append(three, c)
			}
		}
	}
	// A wheel saves the build, and the build may not work.
	slices.SortStableFunc(three, func(a, b choice) int {
		switch {
		case a.wheel == b.wheel:
			return 0
		case a.wheel:
			return -1
		}
		return 1
	})
	two, py2 := pick(2, 7)
	py2 = py2 && date < py2End
	if len(tags) > 0 && !two.wheel {
		py2 = false // the author published no wheel for Python 2, so it is not meant to work
	}
	if len(three) > 0 {
		order = append(order, three[0])
	}
	if py2 {
		order = append(order, two)
	}
	if len(three) > 1 {
		order = append(order, three[1])
	}
	if len(order) > 2 && (order[0].wheel || py2 && !order[2].wheel) {
		// What fails on both sides of that divide rarely works on the next version.
		order = order[:2]
	}
	var out []Runtime
	for _, c := range order {
		out = append(out, pythonRuntime(c.v, native && !c.wheel))
	}
	if !native && len(order) > 0 && !order[0].wheel {
		// Built from source and maybe with compiled parts that no wheel gave
		// away: the last try has a compiler.
		last := order[0]
		if py2 {
			last = two
		}
		out = append(out[:min(2, len(out))], pythonRuntime(last.v, true))
	}
	return out[:min(3, len(out))]
}

// wheelFits checks a "python-abi" pair of wheel tags.
func wheelFits(tag string, major, minor int) bool {
	py, abi, _ := strings.Cut(tag, "-")
	full := fmt.Sprintf("%d%d", major, minor)
	for _, p := range strings.Split(py, ".") {
		switch {
		case p == "py"+strconv.Itoa(major), p == "py"+full:
			return abi == "none"
		case p == "cp"+full:
			// Python 2.7 images have a wide unicode build.
			return major == 3 || abi == "none" || strings.Contains(abi, "cp27mu")
		case strings.HasPrefix(p, "cp3") && major == 3 && strings.Contains(abi, "abi3"):
			if n, err := strconv.Atoi(p[3:]); err == nil && n <= minor {
				return true
			}
		case strings.HasPrefix(p, "py"+strconv.Itoa(major)) && abi == "none":
			if n, err := strconv.Atoi(p[3:]); err == nil && n <= minor {
				return true
			}
		}
	}
	return false
}

var pySpecRE = regexp.MustCompile(`^(===?|!=|~=|<=|>=|<|>)?\s*v?(\d{1,4})(?:\.(\d{1,4}))?(?:\.(\d{1,4}))?(\.\*)?[a-z0-9.+*]*$`)

// pythonAllowed evaluates a Requires-Python value. The patch level counts as
// very high, and parts it does not understand are ignored.
func pythonAllowed(spec string, major, minor int) bool {
	have := []int{major, minor, 99}
	for _, part := range strings.Split(spec, ",") {
		m := pySpecRE.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			continue
		}
		var v []int
		for _, s := range m[2:5] {
			if s != "" {
				n, _ := strconv.Atoi(s)
				v = append(v, n)
			}
		}
		prefix := slices.Equal(have[:len(v)], v)
		full := append(slices.Clone(v), 0, 0)[:3]
		cmp := slices.Compare(have, full)
		ok := true
		switch m[1] {
		case ">=":
			ok = cmp >= 0
		case ">":
			ok = cmp > 0 && !(len(v) == 3 && prefix)
		case "<":
			ok = cmp < 0
		case "<=":
			// Authors who write "<=3.9" mean 3.9.x too.
			ok = cmp <= 0 || prefix
		case "!=":
			ok = !(m[5] != "" && prefix)
		case "~=":
			ok = cmp >= 0 && slices.Equal(have[:max(1, len(v)-1)], v[:max(1, len(v)-1)])
		default:
			ok = prefix
		}
		if !ok {
			return false
		}
	}
	return true
}

func (pypi) Plan(r Request) (Plan, error) {
	if err := (pypi{}).CheckName(r.Package); err != nil {
		return Plan{}, err
	}
	if v := r.Release.Version; !version.PEP440().Valid(v) || !pypiVersionRE.MatchString(v) {
		return Plan{}, fmt.Errorf("%q is not a valid Python version number", v)
	}
	if err := checkMain(r, (pypi{}).Extensions()); err != nil {
		return Plan{}, err
	}
	if stem := strings.TrimSuffix(path.Base(r.Main), ".py"); pypiNormalize(stem) == pypiNormalize(r.Package) {
		return Plan{}, fmt.Errorf("rename the reproducer: %s would be imported instead of the package", r.Main)
	}
	py := strings.TrimSuffix(strings.TrimPrefix(r.Runtime.ID, "python"), "-full")
	if major, minor, ok := strings.Cut(py, "."); !ok || len(major) != 1 || strings.Trim(minor, "0123456789") != "" || minor == "" {
		return Plan{}, fmt.Errorf("runtime %q is not a Python version such as python3.12", r.Runtime.ID)
	}
	with := []string{}
	for _, w := range r.With {
		m := pypiWithRE.FindStringSubmatch(w)
		if m == nil || len(w) > 300 {
			return Plan{}, fmt.Errorf("%q is not a package with an optional version (links and files are not allowed)", w)
		}
		if pypiNormalize(m[1]) == pypiNormalize(r.Package) && strings.ContainsAny(w, "<>=~") {
			return Plan{}, fmt.Errorf("%s is the package under test, so its version cannot be set", m[1])
		}
		with = append(with, w)
	}
	before := ""
	if !r.Before.IsZero() {
		b := r.Before
		if b.Before(r.Release.Published) {
			b = r.Release.Published
		}
		before = b.UTC().Add(time.Second).Format(time.RFC3339)
	}
	req, err := json.Marshal(map[string]any{
		"name": r.Package, "version": r.Release.Version, "python": py, "before": before, "with": with,
	})
	if err != nil {
		return Plan{}, err
	}
	return Plan{
		Files: map[string][]byte{
			"build/request.json":           req,
			"build/pypi_fetch.py":          pypiFetchPy,
			"build/pypi_build.py":          pypiBuildPy,
			"build/boot/sitecustomize.py":  pypiSitePy,
			"python-path/sitecustomize.py": pypiSitePy,
		},
		Steps: []Step{{
			Name: "install", Image: pypiInstaller, Network: true, Dir: "/tmp",
			Argv: []string{"/usr/local/bin/python3", "-I", "/work/build/pypi_fetch.py", "/work/build/request.json"},
		}, {
			Name: "build", Dir: "/tmp", Timeout: 15 * time.Minute,
			Argv: []string{"/bin/sh", "-c", "[ -e /work/build/order.json ] || exit 0; exec python /work/build/pypi_build.py"},
		}},
		RunFiles: r.ReproFiles,
		Run: Step{
			Name: "run", Dir: "/work/repro", Argv: []string{"python", "/work/repro/" + r.Main},
			Env: map[string]string{
				"PYTHONPATH": "/work/python-path", "PYTHONDONTWRITEBYTECODE": "1",
				"PYTHONIOENCODING": "utf-8", "PYTHONUNBUFFERED": "1",
			},
		},
	}, nil
}

func (pypi) Template(pkg string) string {
	module := strings.ReplaceAll(pypiNormalize(pkg), "-", "_")
	return fmt.Sprintf(`# whichver: package = pypi:%s
#
# Runs once for every release of the package, each time in a container without
# network. Print one line that says what you saw:
#
#   whichver: affected      the problem is there
#   whichver: unaffected    the same call works as it should
#   whichver: absent        this release does not have the feature yet
#
# A crash or no such line counts as unknown, so do not guess. Old releases may
# run on Python 2.7: keep to syntax that both versions have.
import sys

import %s as pkg

if not hasattr(pkg, "the_function"):
    print("whichver: absent the_function is not there")
    sys.exit(0)

result = pkg.the_function("the input that triggers the problem")
print("whichver: affected" if result == "the wrong answer" else "whichver: unaffected")
`, pkg, module)
}
