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
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

func init() { Register(gem{}) }

type gem struct{}

// gemInstaller resolves and downloads; gem_fetch.rb relies on its RubyGems.
const gemInstaller = "ruby:3.4"

var (
	//go:embed gem_fetch.rb
	gemFetchRB []byte
	//go:embed gem_build.rb
	gemBuildRB []byte
	//go:embed gem_activate.rb
	gemActivateRB []byte
)

func (gem) Name() string           { return "gem" }
func (gem) OSVName() string        { return "RubyGems" }
func (gem) Scheme() version.Scheme { return version.Gem() }
func (gem) Extensions() []string   { return []string{".rb"} }
func (gem) Purl(pkg string) string { return "pkg:gem/" + pkg }

var (
	gemNameRE = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
	gemReqRE  = regexp.MustCompile(`^(?:(?:=|!=|>=|<=|~>|>|<) ?)?[0-9]+(?:\.[0-9A-Za-z]+)*$`)
)

func (gem) CheckName(pkg string) error {
	if len(pkg) > 200 || !gemNameRE.MatchString(pkg) || strings.HasSuffix(strings.ToLower(pkg), ".gem") {
		return fmt.Errorf("%q is not a valid gem name", pkg)
	}
	return nil
}

// Releases reads the registry's compact index. Yanked gems are not in it: they
// cannot be installed any more.
func (gem) Releases(ctx context.Context, c *http.Client, pkg string) ([]model.Release, error) {
	if err := (gem{}).CheckName(pkg); err != nil {
		return nil, err
	}
	body, err := registryGet(ctx, c, "https://index.rubygems.org/info/"+pkg, "text/plain", "RubyGems", pkg)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	rels, err := gemParse(io.LimitReader(body, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("cannot read RubyGems' answer for %s: %w", pkg, err)
	}
	return rels, nil
}

// gemParse reads lines such as
//
//	1.18.0-x86_64-linux racc:~> 1.4|checksum:cafe,ruby:>= 3.0&< 3.4.dev,created_at:2024-12-29T11:00:00Z
func gemParse(r io.Reader) ([]model.Release, error) {
	s := version.Gem()
	at := map[string]int{}
	var rels []model.Release
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 4<<20)
	for sc.Scan() {
		head, rest, ok := strings.Cut(sc.Text(), " ")
		if !ok {
			continue
		}
		v, platform, _ := strings.Cut(head, "-")
		if !s.Valid(v) || platform != "" && !gemPlatform(platform) {
			continue
		}
		rel := model.Release{Version: v, Prerelease: s.Prerelease(v), Meta: map[string]string{}}
		_, extra, _ := strings.Cut(rest, "|")
		for _, x := range strings.Split(extra, ",") {
			switch k, val, _ := strings.Cut(x, ":"); k {
			case "created_at":
				rel.Published, _ = time.Parse(time.RFC3339, val)
			case "ruby":
				if len(val) < 200 {
					rel.Meta["ruby"] = val
				}
			}
		}
		i, dup := at[v]
		switch {
		case !dup:
			at[v] = len(rels)
			rels = append(rels, rel)
		case platform == "": // the source gem's requirement is the wider one
			rels[i] = rel
		}
	}
	return rels, sc.Err()
}

// gemPlatform reports whether a gem with compiled parts runs in a glibc
// container here.
func gemPlatform(p string) bool {
	cpu := gemCPU()
	return p == cpu+"-linux" || p == cpu+"-linux-gnu"
}

func gemCPU() string {
	if runtime.GOARCH == "arm64" {
		return "aarch64"
	}
	return "x86_64"
}

// rubies are the Ruby lines in use here, oldest first, with their last version
// and the day they became usual. Docker no longer serves images before 2.1.
var rubies = []struct {
	id, last, since string
}{
	{"2.1", "2.1.10", ""}, {"2.7", "2.7.8", "2016-01-01"}, {"3.1", "3.1.7", "2022-06-01"}, {"3.4", "3.4.8", "2025-02-01"},
}

// Runtimes starts with the Ruby of the release's time; Ruby 2.7 runs most code
// written since 2008, and a newer or older neighbour is the fallback.
func (gem) Runtimes(r model.Release) []Runtime {
	era := 1
	if !r.Published.IsZero() {
		date := r.Published.Format(time.DateOnly)
		for i, x := range rubies {
			if x.since <= date {
				era = i
			}
		}
	}
	order := map[int][]int{0: {1, 0, 3}, 1: {1, 0, 3}, 2: {2, 1, 3}, 3: {3, 2, 1}}[era]
	if want := r.Meta["ruby"]; want != "" {
		ok := func(i int) bool { return gemSatisfies(want, rubies[i].last) }
		if !slices.ContainsFunc(order, ok) {
			for i := range rubies {
				if ok(i) {
					order[2] = i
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
	for _, i := range order {
		// The full images: a gem does not say in the index whether it has to be compiled.
		out = append(out, Runtime{ID: "ruby" + rubies[i].id, Image: "ruby:" + rubies[i].id})
	}
	return out
}

// gemSatisfies checks a requirement such as ">= 2.0&< 3.4.dev".
func gemSatisfies(req, v string) bool {
	s := version.Gem()
	for _, part := range strings.Split(req, "&") {
		op, want, ok := strings.Cut(strings.TrimSpace(part), " ")
		if !ok || !s.Valid(want) {
			continue
		}
		c := s.Compare(v, want)
		pass := true
		switch op {
		case "=":
			pass = c == 0
		case "!=":
			pass = c != 0
		case ">":
			pass = c > 0
		case ">=":
			pass = c >= 0
		case "<":
			pass = c < 0
		case "<=":
			pass = c <= 0
		case "~>":
			// Below the next value of the last but one part.
			p := strings.Split(want, ".")
			p = p[:max(1, len(p)-1)]
			n, err := strconv.Atoi(p[len(p)-1])
			p[len(p)-1] = strconv.Itoa(n + 1)
			pass = c >= 0 && (err != nil || s.Compare(v, strings.Join(p, ".")) < 0)
		}
		if !pass {
			return false
		}
	}
	return true
}

var gemRuntimeRE = regexp.MustCompile(`^(?:ruby|docker\.io/library/ruby:|ruby:)([0-9]+\.[0-9]+)`)

func (gem) Plan(r Request) (Plan, error) {
	if err := (gem{}).CheckName(r.Package); err != nil {
		return Plan{}, err
	}
	if v := r.Release.Version; !version.Gem().Valid(v) || strings.Contains(v, "-") {
		return Plan{}, fmt.Errorf("%q is not a valid gem version", v)
	}
	if err := checkMain(r, (gem{}).Extensions()); err != nil {
		return Plan{}, err
	}
	m := gemRuntimeRE.FindStringSubmatch(r.Runtime.ID)
	if m == nil {
		return Plan{}, fmt.Errorf("runtime %q is not a Ruby version such as ruby:3.1", r.Runtime.ID)
	}
	ruby := m[1] + ".99"
	for _, x := range rubies {
		if x.id == m[1] {
			ruby = x.last
		}
	}
	with := [][2]any{}
	for _, w := range r.With {
		name, reqs, err := gemWith(w)
		if err != nil {
			return Plan{}, err
		}
		if name == r.Package {
			return Plan{}, fmt.Errorf("%s is the package under test already", name)
		}
		with = append(with, [2]any{name, reqs})
	}
	before := ""
	if !r.Before.IsZero() {
		b := r.Before
		if b.Before(r.Release.Published) {
			b = r.Release.Published
		}
		before = b.UTC().Format(time.RFC3339)
	}
	req, err := json.Marshal(map[string]any{
		"name": r.Package, "version": r.Release.Version, "ruby": ruby, "cpu": gemCPU(), "before": before, "with": with,
	})
	if err != nil {
		return Plan{}, err
	}
	// Setting GEM_HOME alone keeps the gems that come with Ruby in reach.
	env := map[string]string{"GEM_HOME": "/work/gems", "BUNDLE_APP_CONFIG": "/tmp/bundle"}
	run := map[string]string{"WHICHVER_GEM": r.Package}
	for k, v := range env {
		run[k] = v
	}
	return Plan{
		Files: map[string][]byte{
			"build/request.json": req, "build/gem_fetch.rb": gemFetchRB,
			"build/gem_build.rb": gemBuildRB, "build/gem_activate.rb": gemActivateRB,
		},
		Steps: []Step{{
			Name: "install", Image: gemInstaller, Network: true, Dir: "/tmp",
			Argv: []string{"/usr/local/bin/ruby", "/work/build/gem_fetch.rb"},
		}, {
			Name: "build", Dir: "/tmp", Env: env, Timeout: 15 * time.Minute,
			Argv: []string{"ruby", "/work/build/gem_build.rb", r.Package},
		}},
		RunFiles: r.ReproFiles,
		Run: Step{
			Name: "run", Dir: "/work/repro", Env: run,
			Argv: []string{"ruby", "-r", "/work/build/gem_activate.rb", "/work/repro/" + r.Main},
		},
	}, nil
}

// gemWith splits an extra dependency in the syntax of `gem install`: "name" or
// "name:requirement", several requirements separated by commas.
func gemWith(w string) (name string, reqs []string, err error) {
	name, spec, ok := strings.Cut(w, ":")
	if err := (gem{}).CheckName(name); err != nil {
		return "", nil, err
	}
	reqs = []string{}
	if !ok {
		return name, reqs, nil
	}
	for _, q := range strings.Split(spec, ",") {
		q = strings.TrimSpace(q)
		if len(q) > 100 || !gemReqRE.MatchString(q) {
			return "", nil, fmt.Errorf("%q: %q is not a gem version or requirement, like rack:2.0.1 or rack:~>2.0", w, q)
		}
		reqs = append(reqs, q)
	}
	return name, reqs, nil
}

func (gem) Template(pkg string) string {
	return fmt.Sprintf(`# whichver: package = gem:%s
#
# Runs once for every release of the gem, each time in a container without
# network. Print one line that says what you saw:
#
#   whichver: affected      the problem is there
#   whichver: unaffected    the same call works as it should
#   whichver: absent        this release does not have the feature yet
#
# A crash or no such line counts as unknown, so do not guess. Old releases run
# on Ruby 2.7 or 2.1: keep to syntax that they have.
require %s

unless defined?(TheModule) && TheModule.respond_to?(:the_method)
  puts "whichver: absent the_method is not there"
  exit
end

result = TheModule.the_method("the input that triggers the problem")
puts result == "the wrong answer" ? "whichver: affected" : "whichver: unaffected"
`, pkg, strconv.Quote(strings.ReplaceAll(pkg, "-", "/")))
}
