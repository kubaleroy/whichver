package ecosystem

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/kubaleroy/whichver/internal/model"
)

func TestPypiNames(t *testing.T) {
	for _, s := range []string{"requests", "PyYAML", "zope.interface", "ruamel.yaml.clib", "a", "backports.ssl_match_hostname"} {
		if err := (pypi{}).CheckName(s); err != nil {
			t.Errorf("%q: %v", s, err)
		}
	}
	for _, s := range []string{"", "-r", "a/b", "a-", ".a", "a b", "a==1", "a\n", "../a", "a@http://x", "a[b]", "é"} {
		if (pypi{}).CheckName(s) == nil {
			t.Errorf("%q was accepted", s)
		}
	}
	if got := (pypi{}).Purl("Zope.Interface_x"); got != "pkg:pypi/zope-interface-x" {
		t.Error(got)
	}
}

func TestPypiParse(t *testing.T) {
	const doc = `{"info":{},"releases":{
	 "1.0":[{"filename":"x-1.0.tar.gz","packagetype":"sdist","upload_time_iso_8601":"2015-05-02T00:00:00.5Z","yanked":true},
	        {"filename":"x-1.0-cp27-cp27mu-manylinux1_x86_64.manylinux1_aarch64.whl","packagetype":"bdist_wheel","upload_time_iso_8601":"2015-05-01T00:00:00Z","yanked":false},
	        {"filename":"x-1.0-cp27-none-win32.whl","packagetype":"bdist_wheel"}],
	 "1.1rc1":[{"filename":"x-1.1rc1-py2.py3-none-any.whl","packagetype":"bdist_wheel","requires_python":">=3.6","yanked":true}],
	 "2.0":[],"bad version":[{"filename":"x"}],"3.0":["junk"],"4.0":{"a":1}}}`
	rels, err := pypiParse(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	var v []string
	for _, r := range rels {
		v = append(v, r.Version)
	}
	if !slices.Equal(v, []string{"1.0", "1.1rc1", "3.0"}) {
		t.Fatal(v)
	}
	a, b := rels[0], rels[1]
	if a.Yanked || !a.Published.Equal(day("2015-05-01")) || a.Meta["tags"] != "cp27-cp27mu" || a.Meta["sdist"] == "" || a.Meta["native"] == "" {
		t.Errorf("%+v", a)
	}
	if !b.Yanked || !b.Prerelease || b.Meta["requires_python"] != ">=3.6" || b.Meta["tags"] != "py2.py3-none" {
		t.Errorf("%+v", b)
	}
}

func TestPythonAllowed(t *testing.T) {
	for _, c := range []struct {
		spec         string
		major, minor int
		want         bool
	}{
		{"", 3, 6, true}, {">=3.6", 3, 6, true}, {">=3.7", 3, 6, false}, {">=2.7, !=3.0.*, !=3.6.*", 3, 6, false},
		{">=2.7, !=3.0.*, !=3.1.*", 2, 7, true}, {">=3.6.1", 3, 6, true}, {"<4", 3, 14, true}, {"<3.12", 3, 12, false},
		{"~=3.7", 3, 9, true}, {"~=3.7.0", 3, 9, false}, {"==3.8.*", 3, 8, true}, {"==3.8.*", 3, 9, false}, {">3.6", 3, 6, true},
		{"<=3.9", 3, 9, true}, {"<=3.9", 3, 10, false}, {">=3", 2, 7, false}, {"nonsense", 3, 9, true}, {">=3.8,<4.0,!=3.9.7", 3, 9, true},
	} {
		if got := pythonAllowed(c.spec, c.major, c.minor); got != c.want {
			t.Errorf("%q with %d.%d = %v", c.spec, c.major, c.minor, got)
		}
	}
}

func TestWheelFits(t *testing.T) {
	for _, c := range []struct {
		tag          string
		major, minor int
		want         bool
	}{
		{"py2.py3-none", 3, 9, true}, {"py2.py3-none", 2, 7, true}, {"py3-none", 2, 7, false}, {"py27-none", 2, 7, true},
		{"cp36-cp36m", 3, 6, true}, {"cp36-cp36m", 3, 7, false}, {"cp36-abi3", 3, 11, true}, {"cp38-abi3", 3, 7, false},
		{"cp27-cp27m", 2, 7, false}, {"cp27-cp27mu", 2, 7, true}, {"cp310-cp310", 3, 10, true}, {"cp310-cp310", 3, 1, false},
		{"py36-none", 3, 9, true}, {"", 3, 9, false}, {"cp3-abi3", 3, 9, false},
	} {
		if got := wheelFits(c.tag, c.major, c.minor); got != c.want {
			t.Errorf("%q with %d.%d = %v", c.tag, c.major, c.minor, got)
		}
	}
}

func TestPypiRuntimes(t *testing.T) {
	for _, c := range []struct{ date, meta, want string }{
		{"2012-01-01", "sdist=1", "python3.6 python2.7 python2.7-full"},
		{"2012-01-01", "sdist=1;native=1", "python3.6-full python2.7-full python3.7-full"},
		{"2016-01-01", "sdist=1;tags=py2.py3-none", "python3.6 python2.7"},
		{"2016-01-01", "tags=py2-none", "python2.7"},
		{"2019-10-15", "sdist=1;native=1;tags=cp36-cp36m cp37-cp37m;requires_python=>=3.5", "python3.7 python3.6"},
		{"2022-06-01", "sdist=1;requires_python=>=3.7", "python3.10 python3.9 python3.10-full"},
		{"2026-06-01", "sdist=1;tags=py3-none;requires_python=>=3.9", "python3.14 python3.13"},
		{"2026-06-01", "native=1;tags=cp310-cp310", "python3.10"},
		{"2026-06-01", "", ""},
	} {
		m := map[string]string{}
		for _, kv := range strings.Split(c.meta, ";") {
			k, v, _ := strings.Cut(kv, "=")
			m[k] = v
		}
		if got := ids((pypi{}).Runtimes(model.Release{Published: day(c.date), Meta: m})); got != c.want {
			t.Errorf("%v: %s", c, got)
		}
	}
}

func TestPypiPlan(t *testing.T) {
	r := Request{
		Package: "PyYAML", Release: model.Release{Version: "3.10", Published: day("2011-05-30")}, Runtime: pythonRuntime("2.7", true),
		ReproFiles: map[string][]byte{"poc.py": []byte("1")}, Main: "poc.py", With: []string{"six>=1.0,<2", "x[a,b]"}, Before: day("2011-05-31"),
	}
	p := checkPlan(t, pypi{}, r)
	var req map[string]any
	if err := json.Unmarshal(p.Files["build/request.json"], &req); err != nil || req["python"] != "2.7" || req["before"] != "2011-05-31T00:00:01Z" {
		t.Error(req, err)
	}
	for name, f := range map[string]func(*Request){
		"version": func(r *Request) { r.Release.Version = "1 --x" }, "name": func(r *Request) { r.Package = "-r" },
		"url": func(r *Request) { r.With = []string{"a @ https://x"} }, "option": func(r *Request) { r.With = []string{"--index-url=x"} },
		"file": func(r *Request) { r.With = []string{"./a"} }, "marker": func(r *Request) { r.With = []string{"a; x"} },
		"newline": func(r *Request) { r.With = []string{"a\n-e ."} }, "same": func(r *Request) { r.With = []string{"pyyaml==1"} },
		"runtime": func(r *Request) { r.Runtime.ID = "python3.x" },
		"shadow":  func(r *Request) { r.Main = "pyyaml.py"; r.ReproFiles = map[string][]byte{"pyyaml.py": nil} },
	} {
		bad := r
		f(&bad)
		if _, err := (pypi{}).Plan(bad); err == nil {
			t.Errorf("%s: bad request was accepted", name)
		}
	}
}
