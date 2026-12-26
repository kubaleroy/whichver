package ecosystem

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
)

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func ids(rts []Runtime) string {
	var s []string
	for _, r := range rts {
		s = append(s, r.ID)
	}
	return strings.Join(s, " ")
}

func TestNpmCheckName(t *testing.T) {
	for _, s := range []string{"lodash", "JSONStream", "@babel/core", "socket.io", "a", "node_redis", "7zip", "@types/node"} {
		if err := (npm{}).CheckName(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{"", "-g", "--registry=x", ".bin", "a/b", "@a", "@a/b/c", "@a/", "../x", "a b", "a@1", "x.tgz", "x.TAR.GZ",
		"http://x", "github:a/b", "a\n", "a\x00", "node_modules", "@-a/b", "@a/-b", "é", strings.Repeat("a", 215)} {
		if (npm{}).CheckName(s) == nil {
			t.Errorf("%q was accepted", s)
		}
	}
}

func TestNpmWith(t *testing.T) {
	for in, want := range map[string][2]string{
		"express":            {"express", "*"},
		"express@4":          {"express", "4"},
		"@scope/a@^1.2 || 3": {"@scope/a", "^1.2 || 3"},
		"@scope/a":           {"@scope/a", "*"},
		"a@next":             {"a", "next"},
	} {
		n, s, err := npmWith(in)
		if err != nil || n != want[0] || s != want[1] {
			t.Errorf("%q = %q %q %v", in, n, s, err)
		}
	}
	for _, in := range []string{"a@file:../x", "a@git+ssh://x", "a@user/repo", "user/repo", "a@npm:b@1", "a@1.tgz", "a@./x", "a@..", "--x", "a@", "a@~/x", "a@http://x/y"} {
		if n, s, err := npmWith(in); err == nil {
			t.Errorf("%q was accepted as %q %q", in, n, s)
		}
	}
}

func TestNpmParse(t *testing.T) {
	const doc = `{"_id":"x","readme":"long","versions":{
		"1.0.0":{"name":"x","engines":["node >= 0.4"],"scripts":{"install":"node-gyp rebuild"},"dependencies":[]},
		"1.1.0-beta.1":{"engines":{"node":">=4"},"dependencies":{"a":"1"},"deprecated":"no"},
		"1.2.0":"garbage","2.0.0":{"engines":{"node":7},"scripts":"x"},"nope":{},"1.0.0-a.tgz":{}},
		"time":{"created":"2012-01-01T00:00:00.000Z","1.0.0":"2013-02-03T04:05:06.789Z","1.1.0-beta.1":5},"users":{}}`
	rels, err := npmParse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	var v []string
	for _, r := range rels {
		v = append(v, r.Version)
	}
	if want := []string{"1.0.0", "1.1.0-beta.1", "1.2.0", "2.0.0"}; !slices.Equal(v, want) {
		t.Fatalf("versions %v, want %v", v, want)
	}
	if rels[0].Published.UnixMilli() != 1359864306789 || rels[0].Meta["native"] == "" || !rels[1].Prerelease || rels[1].Yanked {
		t.Errorf("%+v", rels[:2])
	}
	if want := map[string]string{"node": ">=4", "deps": "1"}; !reflect.DeepEqual(rels[1].Meta, want) {
		t.Errorf("meta %v", rels[1].Meta)
	}
	for _, bad := range []string{"", "[]", "{", `{"versions":{"1.0.0":`, `{"versions":[1]}`} {
		if _, err := npmParse(strings.NewReader(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	for _, empty := range []string{"null", `{"versions":null}`, `{}`} {
		if rels, err := npmParse(strings.NewReader(empty)); err != nil || len(rels) != 0 {
			t.Errorf("%q: %v %v", empty, rels, err)
		}
	}
}

type rewrite struct{ to string }

func (r rewrite) RoundTrip(q *http.Request) (*http.Response, error) {
	q = q.Clone(q.Context())
	q.URL.Scheme, q.URL.Host = "http", r.to
	return http.DefaultTransport.RoundTrip(q)
}

func TestRegistryRequests(t *testing.T) {
	var path string
	busy := true
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.EscapedPath()
		switch {
		case strings.Contains(path, "missing"):
			w.WriteHeader(404)
		case busy:
			busy = false
			w.WriteHeader(503)
		default:
			w.Write([]byte(`{"versions":{"1.0.0":{}},"releases":{"1.0":[{"filename":"a-1.0.tar.gz","packagetype":"sdist"}]}}`))
		}
	}))
	defer s.Close()
	c := &http.Client{Transport: rewrite{s.Listener.Addr().String()}}
	if r, err := (npm{}).Releases(t.Context(), c, "@a/b"); err != nil || len(r) != 1 || path != "/@a%2Fb" {
		t.Errorf("%v %v %q", r, err, path)
	}
	if r, err := (pypi{}).Releases(t.Context(), c, "A_b.c"); err != nil || len(r) != 1 || path != "/pypi/a-b-c/json" {
		t.Errorf("%v %v %q", r, err, path)
	}
	if _, err := (npm{}).Releases(t.Context(), c, "missing"); err == nil || !strings.Contains(err.Error(), "no package") {
		t.Error(err)
	}
}

func TestNodeSatisfies(t *testing.T) {
	for _, c := range []struct {
		rng          string
		major, minor int
		want         bool
	}{
		{"*", 24, 0, true}, {"", 24, 0, true}, {">=4", 24, 0, true}, {">= 0.8.0", 0, 10, true}, {"0.10.x", 0, 10, true},
		{"0.10.x", 4, 9, false}, {"~0.8", 0, 10, false}, {"^18 || >=20", 22, 1, true}, {"^18 || >=20", 14, 1, false},
		{"6.* || 8.*", 6, 17, true}, {">=0.6 <0.11", 0, 10, true}, {">=0.6 <0.11", 4, 9, false}, {"10 - 14", 14, 21, true},
		{"10 - 14", 18, 1, false}, {"^20.19.0 || >=22.12.0", 22, 20, true}, {"<=14", 14, 21, true}, {">14", 14, 21, false},
		{"v18", 18, 3, true}, {"latest", 24, 1, false}, {"~18.12", 18, 20, false}, {"99999999999999999999", 24, 1, false},
	} {
		if got := nodeSatisfies(c.rng, c.major, c.minor); got != c.want {
			t.Errorf("%q with %d.%d = %v", c.rng, c.major, c.minor, got)
		}
	}
}

func TestNpmRuntimes(t *testing.T) {
	for _, c := range []struct{ date, engines, native, want string }{
		{"2012-05-01", "", "", "node24 node10 node4"},
		{"2012-05-01", ">=0.4", "1", "node0.10 node4 node24"},
		{"2017-05-01", "", "", "node24 node10 node6"},
		{"2017-05-01", "", "1", "node6 node10 node24"},
		{"2023-05-01", ">=14", "", "node24 node18 node14"},
		{"2026-06-01", "", "", "node24 node22"},
		{"2026-11-20", ">=26", "", "node26 node24"},
		{"2016-01-01", "4.x", "", "node4 node24 node10"},
		{"2016-01-01", "7.x", "", "node24 node10 node4"},
	} {
		r := model.Release{Published: day(c.date), Meta: map[string]string{"node": c.engines, "native": c.native}}
		if got := ids((npm{}).Runtimes(r)); got != c.want {
			t.Errorf("%v: %s", c, got)
		}
	}
	if got := ids((npm{}).Runtimes(model.Release{})); got != "node24 node10 node6" {
		t.Error(got)
	}
}

// checkPlan holds what must be true for every plan.
func checkPlan(t *testing.T, e Ecosystem, r Request) Plan {
	t.Helper()
	p, err := e.Plan(r)
	if err != nil {
		t.Fatal(err)
	}
	if p.Run.Network {
		t.Error("the run has network access")
	}
	ran := false
	for _, s := range p.Steps {
		if s.Network && ran {
			t.Error("a download follows a step that ran package code")
		}
		ran = ran || !s.Network
	}
	r2 := r
	r2.ReproFiles, r2.Main = map[string][]byte{"other" + e.Extensions()[0]: []byte("x")}, "other"+e.Extensions()[0]
	p2, err := e.Plan(r2)
	if err != nil || !reflect.DeepEqual(p.Files, p2.Files) || !reflect.DeepEqual(p.Steps, p2.Steps) {
		t.Error("the install depends on the reproducer")
	}
	return p
}

func TestNpmPlan(t *testing.T) {
	r := Request{
		Package: "@a/b", Release: model.Release{Version: "1.2.3", Published: day("2015-01-02"), Meta: map[string]string{"native": "1", "scripts": "1"}},
		Runtime: nodeRuntime(10), ReproFiles: map[string][]byte{"poc.mjs": []byte("1")}, Main: "poc.mjs",
		With: []string{"c@^2"}, Before: day("2014-01-01"),
	}
	p := checkPlan(t, npm{}, r)
	var pkg struct{ Dependencies map[string]string }
	if err := json.Unmarshal(p.Files["package.json"], &pkg); err != nil ||
		!reflect.DeepEqual(pkg.Dependencies, map[string]string{"@a/b": "1.2.3", "c": "^2"}) {
		t.Errorf("%s %v", p.Files["package.json"], err)
	}
	in := p.Steps[0]
	for _, want := range []string{"--ignore-scripts", "--allow-git=none", "--before=2015-01-02T00:00:00.001Z"} {
		if !slices.Contains(in.Argv, want) {
			t.Errorf("no %s in %q", want, in.Argv)
		}
	}
	if !in.Network || p.Steps[1].Network || p.Steps[1].Image != "node:10" {
		t.Errorf("%+v", p.Steps)
	}
	if got := strings.Join(p.Run.Argv, " "); got != "node --experimental-modules /work/repro/poc.mjs" {
		t.Error(got)
	}
	r.Release.Meta, r.With, r.Before = nil, nil, time.Time{}
	if p := checkPlan(t, npm{}, r); len(p.Steps) != 1 || bytes.Contains([]byte(strings.Join(p.Steps[0].Argv, " ")), []byte("--before=2")) {
		t.Errorf("%+v", p.Steps)
	}

	for name, f := range map[string]func(*Request){
		"version": func(r *Request) { r.Release.Version = "git://x" }, "archive": func(r *Request) { r.Release.Version = "1.0.0-a.tgz" },
		"name": func(r *Request) { r.Package = "-x" }, "with": func(r *Request) { r.With = []string{"x@file:/etc"} },
		"twice": func(r *Request) { r.With = []string{"@a/b@1"} }, "main": func(r *Request) { r.Main = "x.js" },
		"path": func(r *Request) { r.Main = "../x.js"; r.ReproFiles = map[string][]byte{"../x.js": nil} },
		"ext":  func(r *Request) { r.Main = "x.py"; r.ReproFiles = map[string][]byte{"x.py": nil} },
	} {
		bad := r
		f(&bad)
		if _, err := (npm{}).Plan(bad); err == nil {
			t.Errorf("%s: bad request was accepted", name)
		}
	}
}

func TestTemplates(t *testing.T) {
	for _, e := range []Ecosystem{npm{}, pypi{}} {
		s := e.Template("some-pkg")
		for _, want := range []string{"whichver: affected", "whichver: unaffected", "whichver: absent", "package = " + e.Name() + ":some-pkg"} {
			if !strings.Contains(s, want) {
				t.Errorf("%s: no %q", e.Name(), want)
			}
		}
	}
}
