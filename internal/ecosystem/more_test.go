package ecosystem

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kubaleroy/whichver/internal/model"
)

// Tests of the gem, cargo, composer and go ecosystems.

type cannedHTTP map[string]string

func (c cannedHTTP) RoundTrip(r *http.Request) (*http.Response, error) {
	b, ok := c[r.URL.String()]
	res := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(b)), Request: r, Header: http.Header{}}
	if !ok {
		res.StatusCode = 404
	}
	return res, nil
}

func TestCheckName(t *testing.T) {
	for _, c := range []struct {
		e         Ecosystem
		good, bad []string
	}{
		{gem{}, []string{"rack", "net-ssh", "rubyzip2", "RedCloth", "_"}, nil},
		{cargo{}, []string{"serde", "tokio-util", "Inflector", "a"}, []string{"9a", "a.b"}},
		{composer{}, []string{"monolog/monolog", "phpoffice/phpspreadsheet", "a/b-c_d", "a/b--c"},
			[]string{"monolog", "Monolog/monolog", "a/b/c", "a/-b", "a/b-", "./b", "a/.."}},
		{gomod{}, []string{"github.com/gorilla/mux", "github.com/BurntSushi/toml", "gopkg.in/yaml.v2", "go.uber.org/zap", "github.com/a/b/v2", "rsc.io"},
			[]string{"crypto/tls", "stdlib", "github.com/", "github.com//a", "github.com/a/../b", "github.com/.a", "-a.com/b", "github.com/a@v1", "github.com/a/...", "GitHub.com/a"}},
	} {
		for _, n := range c.good {
			if err := c.e.CheckName(n); err != nil {
				t.Errorf("%s: %v", c.e.Name(), err)
			}
		}
		for _, n := range append(c.bad, "", "-x", "--help", "../x", "a b", "a\nb", "https://example.com/x", "a?b", "a#b", "/etc/passwd", ".", "..", "a%2fb", `a\b`, strings.Repeat("a", 400)) {
			if c.e.CheckName(n) == nil {
				t.Errorf("%s accepts %q", c.e.Name(), n)
			}
		}
	}
}

func TestGemReleases(t *testing.T) {
	c := &http.Client{Transport: cannedHTTP{"https://index.rubygems.org/info/nokogiri": `---
1.4.0 |checksum:aa,created_at:2009-10-31T00:00:00Z
1.4.0-java weakling:>= 0|checksum:bb,created_at:2009-10-31T00:00:00Z
1.18.0-x86_64-linux-gnu racc:~> 1.4|checksum:cc,ruby:< 3.5.dev&>= 3.1,rubygems:>= 3.3.22,created_at:2024-12-29T11:00:00Z
1.18.0 mini_portile2:~> 2.8.2,racc:~> 1.4|checksum:dd,ruby:>= 3.1,created_at:2024-12-29T11:00:01Z
1.18.0.rc1 racc:~> 1.4|checksum:ee,created_at:2024-12-16T00:00:00Z
1.5.0-x86-mingw32 |checksum:ff,created_at:2011-01-01T00:00:00Z
../../x |checksum:ff
junk
`}}
	rels, err := gem{}.Releases(context.Background(), c, "nokogiri")
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 3 || rels[0].Version != "1.4.0" || rels[1].Version != "1.18.0" || rels[1].Meta["ruby"] != ">= 3.1" ||
		rels[1].Published.Year() != 2024 || !rels[2].Prerelease {
		t.Errorf("%+v", rels)
	}
	if _, err := (gem{}).Releases(context.Background(), c, "nothing"); err == nil {
		t.Error("no error for a gem that does not exist")
	}
}

func TestRuntimesByDate(t *testing.T) {
	for _, c := range []struct {
		e          Ecosystem
		when, want string
		meta       map[string]string
	}{
		{gem{}, "2010-01-01", "ruby2.7 ruby2.1 ruby3.4", nil},
		{gem{}, "2026-01-01", "ruby3.4 ruby3.1 ruby2.7", nil},
		{gem{}, "2015-06-01", "ruby2.1 ruby2.7 ruby3.4", map[string]string{"ruby": "~> 2.1.0"}},
		{gem{}, "2024-01-01", "ruby3.4 ruby3.1 ruby2.7", map[string]string{"ruby": ">= 3.2&< 3.5.dev"}},
		{cargo{}, "2016-01-01", "rust1.100 rust1.75 rust1.40", nil},
		{cargo{}, "2022-01-01", "rust1.100 rust1.75", nil},
		{cargo{}, "2022-01-01", "rust1.100", map[string]string{"rust": "1.80"}},
		{cargo{}, "2026-01-01", "rust1.100", nil},
		{composer{}, "2012-01-01", "php5.6 php7.4 php8.4", map[string]string{"php": ">=5.3.0"}},
		{composer{}, "2017-01-01", "php5.6 php7.4 php8.4", map[string]string{"php": "~5.5"}},
		{composer{}, "2020-01-01", "php7.4 php5.6 php8.4", map[string]string{"php": "~7.1"}},
		{composer{}, "2024-01-01", "php8.4 php7.4 php5.6", map[string]string{"php": "^7.2|^8.0"}},
		{gomod{}, "2015-01-01", "go1.27 go1.22 go1.16", nil},
		{gomod{}, "2026-01-01", "go1.27", nil},
	} {
		if got := ids(c.e.Runtimes(model.Release{Published: day(c.when), Meta: c.meta})); got != c.want {
			t.Errorf("%s %s %v: %s, want %s", c.e.Name(), c.when, c.meta, got, c.want)
		}
	}
	for _, e := range []Ecosystem{gem{}, cargo{}, composer{}, gomod{}} {
		if n := len(e.Runtimes(model.Release{})); n == 0 || n > 3 {
			t.Errorf("%s: %d runtimes without a date", e.Name(), n)
		}
	}
}

func TestGemSatisfies(t *testing.T) {
	for _, c := range []struct {
		req, v string
		want   bool
	}{
		{">= 1.9.3", "2.7.8", true}, {"~> 2.0", "2.7.8", true}, {"~> 2.0", "3.1.7", false}, {"~> 2.1.0", "2.7.8", false},
		{"< 3.4.dev&>= 3.0", "3.4.8", false}, {"< 3.4.dev&>= 3.0", "3.1.7", true}, {"!= 2.7.8", "2.7.8", false},
		{"> 0.0.0", "2.1.10", true}, {"nonsense", "2.1.10", true}, {"~> 99999999999999999999", "2.1.10", false},
	} {
		if gemSatisfies(c.req, c.v) != c.want {
			t.Errorf("%s with %s: want %v", c.req, c.v, c.want)
		}
	}
}

func TestCargoReleases(t *testing.T) {
	c := &http.Client{Transport: cannedHTTP{"https://index.crates.io/in/fl/inflector": `{"name":"Inflector","vers":"0.1.0","deps":[],"cksum":"aa","features":{},"yanked":true,"pubtime":"2016-01-02T03:04:05Z"}
{"name":"Inflector","vers":"0.2.0-beta.1","deps":[],"cksum":"aa","features":{},"yanked":false,"rust_version":"1.80"}
{"name":"Inflector","vers":"1","deps":[]}
not json
`}}
	rels, err := cargo{}.Releases(context.Background(), c, "inflector")
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 2 || !rels[0].Yanked || rels[0].Published.Year() != 2016 || !rels[1].Prerelease || rels[1].Meta["rust"] != "1.80" || rels[1].Meta["name"] != "Inflector" {
		t.Errorf("%+v", rels)
	}
}

func TestComposerReleases(t *testing.T) {
	c := &http.Client{Transport: cannedHTTP{"https://repo.packagist.org/p2/a/b.json": `{"minified":"composer/2.0","packages":{"a/b":[
{"name":"a/b","version":"v2.0.0","dist":{"url":"https://example.com/2","type":"zip"},"time":"2020-01-01T00:00:00+00:00","require":{"php":">=7.2"}},
{"version":"2.0.0-RC1","time":"2019-01-01T00:00:00+00:00"},
{"version":"1.1.0","dist":"__unset"},
{"version":"1.0.0","dist":{"url":"https://example.com/1","type":"zip"},"time":"__unset","published-time":"2013-01-30T14:10:34+00:00","require":"__unset"},
{"version":"dev-main"},
{"version":"0.9","dist":{"url":"/etc","type":"path"}}]}}`}}
	rels, err := composer{}.Releases(context.Background(), c, "a/b")
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 3 || rels[0].Version != "v2.0.0" || rels[0].Meta["php"] != ">=7.2" || !rels[1].Prerelease || rels[1].Meta["php"] != ">=7.2" ||
		rels[2].Version != "1.0.0" || rels[2].Published.Year() != 2013 || rels[2].Meta["php"] != "" {
		t.Errorf("%+v", rels)
	}
}

func TestGoReleases(t *testing.T) {
	const at = "https://proxy.golang.org/github.com/!burnt!sushi/toml/@"
	c := &http.Client{Transport: cannedHTTP{
		at + "v/list":                           "v1.0.0\nv1.1.0\nv1.2.0-rc.1\nv2.0.0+incompatible\n../x\n",
		at + "v/v1.0.0.info":                    `{"Version":"v1.0.0","Time":"2018-03-28T19:50:20Z"}`,
		at + "v/v1.1.0.info":                    `{"Version":"v1.1.0","Time":"2019-03-28T19:50:20Z"}`,
		at + "v/v1.2.0-rc.1.info":               `{}`,
		at + "v/v2.0.0+incompatible.info":       `{"Version":"v2.0.0+incompatible","Time":"2020-03-28T19:50:20Z"}`,
		at + "v/v2.0.0+incompatible.mod":        "module x\nretract v1.1.0 // bad\n",
		"https://proxy.golang.org/x.io/@v/list": "",
		"https://proxy.golang.org/x.io/@latest": `{"Version":"v0.0.0-20200101000000-abcdefabcdef","Time":"2020-01-01T00:00:00Z"}`,
	}}
	rels, err := gomod{}.Releases(context.Background(), c, "github.com/BurntSushi/toml")
	if err != nil {
		t.Fatal(err)
	}
	if len(rels) != 4 || rels[0].Published.Year() != 2018 || rels[0].Yanked || !rels[1].Yanked || !rels[2].Prerelease || rels[3].Version != "v2.0.0+incompatible" {
		t.Errorf("%+v", rels)
	}
	if rels, err = (gomod{}).Releases(context.Background(), c, "x.io"); err != nil || len(rels) != 1 || rels[0].Prerelease {
		t.Errorf("never tagged: %+v %v", rels, err)
	}
	if rels, err = (gomod{}).Releases(context.Background(), c, "gone.io"); err == nil {
		t.Errorf("no error for a missing module: %+v", rels)
	}
}

func TestGoRetracted(t *testing.T) {
	got := goRetracted("module x\nretract v1.0.0 // why\nretract (\n\tv1.1.0\n\t[v1.2.0, v1.3.0] // both\n)\nretract [ v2.0.0 , v2.1.0 ]\nretracted v9.0.0\nretract [v1\nretract\n")
	want := [][2]string{{"v1.0.0", "v1.0.0"}, {"v1.1.0", "v1.1.0"}, {"v1.2.0", "v1.3.0"}, {"v2.0.0", "v2.1.0"}}
	if !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

func TestPlans(t *testing.T) {
	for _, c := range []struct {
		e                           Ecosystem
		pkg, version, runtime, main string
		with, badWith, badVersion   []string
	}{
		{gem{}, "rack", "2.0.1", "ruby2.7", "poc.rb", []string{"json", "json:2.0", "json:~>2.0,<2.3"},
			[]string{"json:", "json:~>2;x", "json:--x", "./json", "json:https://x", "rack:1.0"}, []string{"-1", "1.0-java", "1.0/../x"}},
		{cargo{}, "regex", "1.0.0+build", "rust1.40", "poc.rs", []string{"serde", "serde@1.0", "serde@^1/derive,std", "regex/unicode"},
			[]string{"serde@", "serde@path", "serde/", `serde/a"`, "serde@1\"", "regex@1", "a=b", "serde@1,<2"}, []string{"1", "../x", "v1.0.0"}},
		{composer{}, "monolog/monolog", "1.0.0", "php7.4", "poc.php", []string{"psr/log", "psr/log:^1.0 || ^2.0"},
			[]string{"psr", "psr/log:", "psr/log:{}", "monolog/monolog:1.0", "psr/log:1\n"}, []string{"dev-main", "1.0;", "-1"}},
		{gomod{}, "github.com/gorilla/mux", "v1.0.0", "go1.22", "poc.go", []string{"golang.org/x/net", "golang.org/x/net@v0.1.0", "gopkg.in/yaml.v2@latest"},
			[]string{"golang.org/x/net@main", "golang.org/x/net@", "-u", "golang.org/x/...", "github.com/gorilla/mux@v1.1.0", "fmt"}, []string{"1.0.0", "latest", "v1", "v1.0.0 -x"}},
	} {
		req := Request{Package: c.pkg, Release: model.Release{Version: c.version, Published: day("2015-01-01")}, Runtime: Runtime{ID: c.runtime},
			ReproFiles: map[string][]byte{c.main: nil}, Main: c.main, Before: day("2015-01-02")}
		p, err := c.e.Plan(req)
		if err != nil {
			t.Errorf("%s: %v", c.pkg, err)
			continue
		}
		built := false
		for _, s := range p.Steps {
			if s.Network && built {
				t.Errorf("%s: step %s has network after package code ran", c.pkg, s.Name)
			}
			built = built || !s.Network
		}
		if p.Run.Network || len(p.RunFiles) != 1 {
			t.Errorf("%s: bad run step", c.pkg)
		}
		for f := range p.Files {
			if strings.HasPrefix(f, "repro") {
				t.Errorf("%s: plan writes %s", c.pkg, f)
			}
		}
		for _, w := range c.with {
			r := req
			r.With = []string{w}
			if _, err := c.e.Plan(r); err != nil {
				t.Errorf("%s with %q: %v", c.pkg, w, err)
			}
		}
		for _, w := range append(c.badWith, "", "-x", "--x=y", "git+https://x/y", "../y", "a b") {
			r := req
			r.With = []string{w}
			if _, err := c.e.Plan(r); err == nil {
				t.Errorf("%s accepts with %q", c.pkg, w)
			}
		}
		for _, v := range append(c.badVersion, "", "--x", "a\nb") {
			r := req
			r.Release.Version = v
			if _, err := c.e.Plan(r); err == nil {
				t.Errorf("%s accepts version %q", c.pkg, v)
			}
		}
		for _, rt := range []string{"", "node22", "ubuntu:24.04"} {
			r := req
			r.Runtime.ID = rt
			if _, err := c.e.Plan(r); err == nil {
				t.Errorf("%s accepts runtime %q", c.pkg, rt)
			}
		}
		if s := c.e.Template(c.pkg); !strings.Contains(s, "whichver: package = "+c.e.Name()+":"+c.pkg) {
			t.Errorf("%s: the template does not name the package", c.pkg)
		}
	}
}
