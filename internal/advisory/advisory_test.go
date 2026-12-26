package advisory

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

const lodash = "testdata/GHSA-35jh-r3h4-6jhm.json"

func TestLoadRealRecord(t *testing.T) {
	a, err := LoadFile(lodash, "npm", "lodash")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "GHSA-35jh-r3h4-6jhm" || a.URL != "https://github.com/advisories/GHSA-35jh-r3h4-6jhm" ||
		!reflect.DeepEqual(a.Aliases, []string{"CVE-2021-23337"}) || !reflect.DeepEqual(a.Ranges(), []string{"< 4.17.21"}) {
		t.Errorf("got %+v, ranges %v", a, a.Ranges())
	}
	for v, want := range map[string]bool{"0.1.0": true, "0.0.0-0": true, "4.17.20": true, "4.17.21-rc.1": true, "4.17.21": false, "5.0.0": false, "junk": false} {
		if a.Covers(v, version.SemVer()) != want {
			t.Errorf("Covers(%s) = %v", v, !want)
		}
	}
	a, err = LoadFile(lodash, "RubyGems", "lodash-rails")
	if err != nil || !a.Covers("4.17.15", version.Gem()) || a.Covers("4.17.21", version.Gem()) {
		t.Errorf("lodash-rails: %v", err)
	}
	if _, err = LoadFile(lodash, "npm", "left-pad"); err == nil || !strings.Contains(err.Error(), "covers npm:lodash") {
		t.Errorf("wrong package: %v", err)
	}
}

func adv(t *testing.T, affected string) *Advisory {
	t.Helper()
	a, err := Load([]byte(`{"id":"PYSEC-2021-66","affected":[`+affected+`]}`), "PyPI", "Jinja2.Ext")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

const pkgJSON = `"package":{"ecosystem":"PyPI","name":"jinja2__ext"}`

func TestCovers(t *testing.T) {
	for _, c := range []struct{ events, ranges, in, out string }{
		{`{"introduced":"0"}`, ">= 0", "0.dev0 0 99", ""},
		{`{"introduced":"1.0"},{"fixed":"1.5"},{"introduced":"2.0"},{"last_affected":"2.3"}`, ">= 1.0, < 1.5; >= 2.0, <= 2.3", "1.0 1.4 1.5rc1 2 2.3.0", "1.0rc1 1.5 1.9 2.3.1 3"},
		{`{"fixed":"1.5"},{"introduced":"0"}`, "< 1.5; >= 0", "1.4", "1.5 2"},
		{`{"introduced":"1.0"},{"last_affected":"1.0"}`, "= 1.0", "1.0.0", "0.9 1.0.1"},
		{`{"introduced":"1"},{"fixed":"2"},{"introduced":"2"},{"fixed":"3"}`, ">= 1, < 2; >= 2, < 3", "1 2 2.9", "3"},
		{`{"introduced":"0"},{"limit":"2"}`, ">= 0 (limit 2)", "1", "2 3"},
		{`{"introduced":"what"},{"fixed":"2"}`, ">= what, < 2", "", "1 3"},
	} {
		a := adv(t, `{`+pkgJSON+`,"ranges":[{"type":"ECOSYSTEM","events":[`+c.events+`]},{"type":"GIT","events":[{"introduced":"0"}]}]}`)
		if got := strings.Join(a.Ranges(), "; "); got != c.ranges {
			t.Errorf("%s: ranges %q, want %q", c.events, got, c.ranges)
		}
		for _, v := range strings.Fields(c.in) {
			if !a.Covers(v, version.PEP440()) {
				t.Errorf("%s does not cover %s", c.events, v)
			}
		}
		for _, v := range strings.Fields(c.out) {
			if a.Covers(v, version.PEP440()) {
				t.Errorf("%s covers %s", c.events, v)
			}
		}
	}
	a := adv(t, `{`+pkgJSON+`,"versions":["1.0","legacy!"]},{`+pkgJSON+`,"ranges":[{"type":"SEMVER","events":[{"introduced":"3"},{"fixed":"4"}]}]}`)
	for v, want := range map[string]bool{"1.0": true, "1.0.0": true, "legacy!": true, "2": false, "3.1": true, "4": false} {
		if a.Covers(v, version.PEP440()) != want {
			t.Errorf("Covers(%s) = %v", v, !want)
		}
	}
	g, err := Load([]byte(`{"id":"GO-2020-0001","affected":[{"package":{"ecosystem":"Go","name":"x.org/y"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.6.0"}]}]}]}`), "Go", "x.org/y")
	if err != nil || !g.Covers("v1.5.9", version.GoMod()) || g.Covers("v1.6.0", version.GoMod()) {
		t.Errorf("Go record: %v", err)
	}
}

func TestCompare(t *testing.T) {
	a := adv(t, `{`+pkgJSON+`,"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"2"},{"fixed":"5"}]}]}`)
	mk := func(v string, verdict, inferred model.Verdict) model.Result {
		return model.Result{Release: model.Release{Version: v}, Verdict: verdict, Inferred: inferred}
	}
	c := Compare(a, []model.Result{
		mk("1", model.Affected, ""), mk("2", model.Absent, ""), mk("3", model.Unknown, ""), mk("4", model.Affected, ""),
		mk("4.1", model.Skipped, model.Affected), mk("4.2", model.Skipped, ""), mk("5", model.Skipped, model.Affected), mk("6", model.Unaffected, ""),
	}, version.PEP440())
	if !reflect.DeepEqual(c.Missed, []string{"1", "5"}) || !reflect.DeepEqual(c.Overclaimed, []string{"2"}) ||
		!reflect.DeepEqual(c.Unverified, []string{"3", "4.2"}) || c.Agreed != 3 {
		t.Errorf("got %+v", c)
	}
}

func TestLoadIsClean(t *testing.T) {
	a, err := Load([]byte(`{"id":"X\u001b[31m","summary":"a\u001b]0;x\u0007\nb\u202e","details":"a\r\nb","affected":[{`+pkgJSON+`,"versions":["1\u001b[2J"]}]}`), "PyPI", "jinja2-ext")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "X[31m" || a.Summary != "a]0;x b" || a.Details != "a\nb" || a.Versions[0] != "1[2J" || a.URL != "" {
		t.Errorf("got %+v", a)
	}
	for _, bad := range []string{"", "null", "[]", "{}", `{"id":3}`} {
		if _, err := Load([]byte(bad), "npm", "x"); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestCheckID(t *testing.T) {
	for in, want := range map[string]string{
		"ghsa-35JH-r3h4-6jhm": "GHSA-35jh-r3h4-6jhm", " cve-2021-23337": "CVE-2021-23337", "PYSEC-2021-66": "PYSEC-2021-66",
		"MAL-2024-1234": "MAL-2024-1234", "GO-2020-0001": "GO-2020-0001", "RUSTSEC-2021-0001": "RUSTSEC-2021-0001",
		"": "", "GHSA-35jh-r3h4": "", "GHSA-35jh-r3h4-6jh1": "", "CVE-2021-1/../x": "", "CVE-2021-23337?x": "", "../GO-2020-0001": "", "CVE-2021-1\n2": "",
	} {
		if got, err := checkID(in); got != want || (err == nil) != (want != "") {
			t.Errorf("checkID(%q) = %q, %v", in, got, err)
		}
	}
}

func TestFetch(t *testing.T) {
	data, err := os.ReadFile(lodash)
	if err != nil {
		t.Fatal(err)
	}
	const id = "GHSA-35jh-r3h4-6jhm"
	cve := []byte(`{"id":"CVE-2021-23337","aliases":["junk","` + id + `"],"affected":[{"ranges":[{"type":"GIT","events":[{"introduced":"0"}]}]}]}`)
	for _, c := range []struct {
		name, id string
		apiDown  bool
		files    map[string][]byte
		err      string
	}{
		{"api", id, false, map[string][]byte{"/api/" + id: data}, ""},
		{"bucket, api down", id, true, map[string][]byte{"/b/npm/" + id + ".json": data}, ""},
		{"bucket, api without it", id, false, map[string][]byte{"/b/npm/" + id + ".json": data}, ""},
		{"cve through alias", "CVE-2021-23337", false, map[string][]byte{"/api/CVE-2021-23337": cve, "/api/" + id: data}, ""},
		{"cve, api down", "CVE-2021-23337", true, nil, "use the GHSA id"},
		{"nowhere", id, false, nil, "OSV has no advisory"},
		{"other record", id, false, map[string][]byte{"/b/npm/" + id + ".json": cve}, "got the record"},
		{"bad id", "../x", false, nil, "not an advisory id"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if c.apiDown && strings.HasPrefix(r.URL.Path, "/api/") {
					w.WriteHeader(http.StatusForbidden)
				} else if d, ok := c.files[r.URL.Path]; ok {
					w.Write(d)
				} else {
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			oldAPI, oldBucket := apiURL, bucketURL
			defer func() { apiURL, bucketURL = oldAPI, oldBucket }()
			apiURL, bucketURL = srv.URL+"/api/", srv.URL+"/b/"
			a, err := Fetch(context.Background(), nil, c.id, "npm", "lodash")
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Errorf("error %v, want %q", err, c.err)
				}
			} else if err != nil || a.ID != id {
				t.Errorf("got %+v, %v", a, err)
			}
		})
	}
}

func TestFetchLive(t *testing.T) {
	if os.Getenv("WHICHVER_E2E") != "1" {
		t.Skip("set WHICHVER_E2E=1 to use the network")
	}
	for _, c := range []struct{ id, eco, pkg string }{
		{"GHSA-35jh-r3h4-6jhm", "npm", "lodash"}, {"PYSEC-2021-66", "PyPI", "Jinja2"}, {"RUSTSEC-2020-0071", "crates.io", "time"},
	} {
		a, err := Fetch(context.Background(), nil, c.id, c.eco, c.pkg)
		if err != nil {
			t.Errorf("%s: %v", c.id, err)
			continue
		}
		t.Log(a.ID, a.Ranges())
	}
}

func FuzzLoad(f *testing.F) {
	f.Add([]byte(`{"id":"X","affected":[{`+pkgJSON+`,"versions":["1"],"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"2"},{"limit":"*"}]}]}]}`), "1.0")
	f.Fuzz(func(t *testing.T, data []byte, v string) {
		a, err := Load(data, "PyPI", "jinja2-ext")
		if err != nil {
			return
		}
		a.Covers(v, version.PEP440())
		if s, _ := json.Marshal(a.Ranges()); strings.Contains(string(s), `\u001b`) {
			t.Error("escape in ranges")
		}
	})
}

func TestCompareWithAClaimThatCanNotBeRead(t *testing.T) {
	for name, ranges := range map[string]string{
		"commits only":  `[{"type":"GIT","repo":"https://x","events":[{"introduced":"0"},{"fixed":"cafe"}]}]`,
		"not a version": `[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"next"}]}]`,
	} {
		a, err := Load([]byte(`{"id":"X-1","affected":[{"package":{"name":"p","ecosystem":"npm"},"ranges":`+ranges+`}]}`), "npm", "p")
		if err != nil {
			t.Fatal(err)
		}
		c := Compare(a, []model.Result{{Release: model.Release{Version: "1.0.0"}, Verdict: model.Affected}}, version.SemVer())
		if len(c.Missed) > 0 || len(c.Unverified) != 1 {
			t.Errorf("%s: got %+v", name, c)
		}
	}
}
