package ecosystem

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

func init() { Register(composer{}) }

type composer struct{}

// composerInstaller has Composer and a PHP for composer_fetch.php.
const composerInstaller = "composer:2"

var (
	//go:embed composer_fetch.php
	composerFetchPHP []byte
	//go:embed composer_run.php
	composerRunPHP []byte
)

func (composer) Name() string           { return "composer" }
func (composer) OSVName() string        { return "Packagist" }
func (composer) Scheme() version.Scheme { return version.Composer() }
func (composer) Extensions() []string   { return []string{".php"} }
func (composer) Purl(pkg string) string { return "pkg:composer/" + pkg }

var (
	composerNameRE    = regexp.MustCompile(`^[a-z0-9](?:[_.-]?[a-z0-9]+)*/[a-z0-9](?:(?:[_.]|-{1,2})?[a-z0-9]+)*$`)
	composerVersionRE = regexp.MustCompile(`^[0-9A-Za-z.+_-]+$`)
	composerReqRE     = regexp.MustCompile(`^[0-9A-Za-z.^~<>=!*|, @-]+$`)
)

func (composer) CheckName(pkg string) error {
	if len(pkg) > 200 || !composerNameRE.MatchString(pkg) {
		return fmt.Errorf("%q is not a valid Composer package name, like monolog/monolog", pkg)
	}
	return nil
}

func (composer) Releases(ctx context.Context, c *http.Client, pkg string) ([]model.Release, error) {
	if err := (composer{}).CheckName(pkg); err != nil {
		return nil, err
	}
	body, err := registryGet(ctx, c, "https://repo.packagist.org/p2/"+pkg+".json", "application/json", "Packagist", pkg)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	rels, err := composerParse(io.LimitReader(body, 256<<20), pkg)
	if err != nil {
		return nil, fmt.Errorf("cannot read Packagist's answer for %s: %w", pkg, err)
	}
	return rels, nil
}

// composerParse reads "minified" metadata: newest version first, each entry
// with only the keys that differ from the entry before.
func composerParse(r io.Reader, pkg string) ([]model.Release, error) {
	var doc struct {
		Minified string
		Packages map[string][]map[string]json.RawMessage
	}
	if err := json.NewDecoder(r).Decode(&doc); err != nil {
		return nil, err
	}
	list, ok := doc.Packages[pkg]
	if !ok {
		return nil, errors.New("the package is not in it")
	}
	s := version.Composer()
	var rels []model.Release
	seen := map[string]bool{}
	now := map[string]json.RawMessage{}
	for _, diff := range list {
		if doc.Minified == "" {
			clear(now)
		}
		for k, v := range diff {
			if string(v) == `"__unset"` {
				delete(now, k)
			} else {
				now[k] = v
			}
		}
		var v, tagged, listed string
		var dist struct{ URL string }
		var require map[string]string
		json.Unmarshal(now["version"], &v)
		json.Unmarshal(now["time"], &tagged)
		json.Unmarshal(now["published-time"], &listed)
		json.Unmarshal(now["dist"], &dist)
		json.Unmarshal(now["require"], &require)
		// Without an archive it could only come from the source repository.
		if !s.Valid(v) || !composerVersionRE.MatchString(v) || seen[v] || !strings.HasPrefix(dist.URL, "https://") {
			continue
		}
		seen[v] = true
		rel := model.Release{Version: v, Prerelease: s.Prerelease(v), Meta: map[string]string{}}
		// "published-time" is when Packagist first saw the version, for the
		// oldest ones years late.
		for _, t := range []string{tagged, listed} {
			if d, err := time.Parse(time.RFC3339, t); err == nil {
				rel.Published = d
				break
			}
		}
		if p := require["php"]; len(p) < 200 {
			rel.Meta["php"] = p
		}
		rels = append(rels, rel)
	}
	return rels, nil
}

// phps are the PHP lines in use here, oldest first. Docker no longer serves
// images before 5.6.
var phps = []struct {
	major, minor int
	last, since  string
}{{5, 6, "5.6.40", ""}, {7, 4, "7.4.33", "2016-01-01"}, {8, 4, "8.4.10", "2022-01-01"}}

func (composer) Runtimes(r model.Release) []Runtime {
	era := 0
	if r.Published.IsZero() {
		era = 1
	}
	for i, x := range phps {
		if !r.Published.IsZero() && x.since <= r.Published.Format(time.DateOnly) {
			era = i
		}
	}
	order := [][]int{{0, 1, 2}, {1, 0, 2}, {2, 1, 0}}[era]
	if want := r.Meta["php"]; want != "" {
		ok := func(i int) bool { return phpSatisfies(want, phps[i].major, phps[i].minor) }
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
		v := fmt.Sprintf("%d.%d", phps[i].major, phps[i].minor)
		out = append(out, Runtime{ID: "php" + v, Image: "php:" + v + "-cli"})
	}
	return out
}

var (
	phpTildeRE = regexp.MustCompile(`~\s*(\d+\.\d+)([^.\d]|$)`)
	phpOrRE    = regexp.MustCompile(`\|+`)
)

// phpSatisfies reads Composer's syntax as npm's, which differs in "~7.1": that
// means less than 8 here.
func phpSatisfies(rng string, major, minor int) bool {
	return nodeSatisfies(phpOrRE.ReplaceAllString(phpTildeRE.ReplaceAllString(rng, "^$1$2"), "||"), major, minor)
}

var phpRuntimeRE = regexp.MustCompile(`^(?:docker\.io/library/)?php:?([0-9]+)\.([0-9]+)`)

func (composer) Plan(r Request) (Plan, error) {
	if err := (composer{}).CheckName(r.Package); err != nil {
		return Plan{}, err
	}
	if v := r.Release.Version; !version.Composer().Valid(v) || !composerVersionRE.MatchString(v) {
		return Plan{}, fmt.Errorf("%q is not a valid Composer version", v)
	}
	if err := checkMain(r, (composer{}).Extensions()); err != nil {
		return Plan{}, err
	}
	m := phpRuntimeRE.FindStringSubmatch(r.Runtime.ID)
	if m == nil {
		return Plan{}, fmt.Errorf("runtime %q is not a PHP version such as php:8.1-cli", r.Runtime.ID)
	}
	php := m[1] + "." + m[2] + ".99"
	for _, x := range phps {
		if strconv.Itoa(x.major) == m[1] && strconv.Itoa(x.minor) == m[2] {
			php = x.last
		}
	}
	with := map[string]string{}
	for _, w := range r.With {
		name, spec, ok := strings.Cut(w, ":")
		if !ok {
			spec = "*"
		}
		if err := (composer{}).CheckName(name); err != nil {
			return Plan{}, err
		}
		if len(spec) > 200 || !composerReqRE.MatchString(spec) {
			return Plan{}, fmt.Errorf("%q: %q is not a version constraint, like monolog/monolog:^2.0", w, spec)
		}
		if _, dup := with[name]; dup || name == r.Package {
			return Plan{}, fmt.Errorf("%s is asked for twice", name)
		}
		with[name] = spec
	}
	before := ""
	if !r.Before.IsZero() {
		b := r.Before
		if b.Before(r.Release.Published) {
			b = r.Release.Published
		}
		before = b.UTC().Format(time.RFC3339)
	}
	req, err := json.Marshal(map[string]any{"name": r.Package, "version": r.Release.Version, "php": php, "before": before, "with": with})
	if err != nil {
		return Plan{}, err
	}
	return Plan{
		Files: map[string][]byte{
			"build/request.json": req, "build/composer_fetch.php": composerFetchPHP, "build/composer_run.php": composerRunPHP,
		},
		// PHP needs no build step.
		Steps: []Step{{
			Name: "install", Image: composerInstaller, Network: true, Dir: "/tmp",
			Argv: []string{"/usr/local/bin/php", "/work/build/composer_fetch.php"},
		}},
		RunFiles: r.ReproFiles,
		Run: Step{
			Name: "run", Dir: "/work/repro",
			// Scripts that load "vendor/autoload.php" themselves work too.
			Argv: []string{"php", "-d", "display_errors=stderr", "-d", "date.timezone=UTC", "-d", "include_path=.:/work", "-d", "memory_limit=-1",
				"-d", "auto_prepend_file=/work/build/composer_run.php", "/work/repro/" + r.Main},
		},
	}, nil
}

func (composer) Template(pkg string) string {
	return fmt.Sprintf(`<?php
// whichver: package = composer:%s
//
// Runs once for every release of the package, each time in a container without
// network. The autoloader is loaded already. Print one line that says what you
// saw:
//
//   whichver: affected      the problem is there
//   whichver: unaffected    the same call works as it should
//   whichver: absent        this release does not have the feature yet
//
// A crash or no such line counts as unknown, so do not guess. Old releases run
// on PHP 7.4 or 5.6: keep to syntax that they have.

if (!method_exists('Vendor\TheClass', 'theMethod')) {
    echo "whichver: absent theMethod is not there\n";
    exit;
}

$result = (new Vendor\TheClass())->theMethod('the input that triggers the problem');
echo $result === 'the wrong answer' ? "whichver: affected\n" : "whichver: unaffected\n";
`, pkg)
}
