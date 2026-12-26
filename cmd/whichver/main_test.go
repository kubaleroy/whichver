package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kubaleroy/whichver/internal/engine"
	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/report"
)

func call(args ...string) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = dispatch(context.Background(), args, &o, &e)
	return code, o.String(), e.String()
}

func TestUsageErrors(t *testing.T) {
	d := t.TempDir()
	poc := filepath.Join(d, "poc.js")
	os.WriteFile(poc, []byte("// whichver: memory = 1\n"), 0o644)
	plain := filepath.Join(d, "plain.js")
	os.WriteFile(plain, nil, 0o644)
	for _, c := range []struct{ args, want string }{
		{"", "Usage"},
		{"frob", "unknown command"},
		{"run", "needs one script"},
		{"run " + d + "/none.js", "no such file"},
		{"run " + poc + " -p npm:x", `"memory" is not a setting a script can have`},
		{"run " + plain, "say which package"},
		{"run " + plain + " -p nope:x", "unknown ecosystem"},
		{"run " + plain + " -p npm:../../x", ""},
		{"run " + plain + " -p npm:-x", ""},
		{"run " + plain + " -p npm:x --affected-if boom", "use exit=N"},
		{"run " + plain + " -p npm:x --mode slow", "--mode must be"},
		{"run " + plain + " -p npm:x --versions >>1", ""},
		{"run " + plain + " -p npm:x --html - --json -", "only one format"},
		{"run " + plain + " -p npm:x --html " + d + "/no/such/dir", ""},
		{"check " + plain + " -p npm:x", "say which advisory"},
		{"show", "needs one report"},
		{"init lodash", "needs a prefix"},
	} {
		code, _, stderr := call(strings.Fields(c.args)...)
		if code != exitUsage || !strings.Contains(stderr, c.want) {
			t.Errorf("%q: exit %d, %s", c.args, code, stderr)
		}
	}
	if code, out, _ := call("help"); code != 0 || !strings.Contains(out, "Usage") {
		t.Error("help failed")
	}
	if code, _, e := call("run", "-h"); code != 0 || !strings.Contains(e, "-timeout") {
		t.Error("run -h failed")
	}
}

func TestFlagsBeatComments(t *testing.T) {
	var o options
	fs := newFlags("run", "", os.Stderr)
	o.register(fs)
	pos, err := parse(fs, []string{"poc.js", "--timeout", "3s", "-p", "npm:b", "more"})
	if err != nil || len(pos) != 2 {
		t.Fatal(pos, err)
	}
	err = o.merge(fs, []engine.Setting{
		{Key: "package", Value: "npm:a"}, {Key: "timeout", Value: "9s"}, {Key: "with", Value: "x"},
		{Key: "with", Value: "y"}, {Key: "pre", Value: "true"}, {Key: "advisory", Value: "GHSA-1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.pkg != "npm:b" || o.timeout != 3*time.Second || len(o.with) != 2 || !o.pre || o.advisory != "GHSA-1" {
		t.Errorf("%+v", o)
	}
}

func TestInitAndShow(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, p := range []string{"npm:ms", "pypi:six", "gem:rack", "cargo:semver", "composer:twig/twig", "go:github.com/gorilla/mux"} {
		if code, _, e := call("init", p); code != 0 {
			t.Errorf("init %s: %s", p, e)
		}
	}
	if code, _, e := call("init", "npm:ms"); code != exitUsage || !strings.Contains(e, "exists already") {
		t.Errorf("init overwrote a file: %d %s", code, e)
	}
	f, _ := os.Create("r.json")
	report.JSON(f, &model.Report{Schema: 1, Ecosystem: "npm", Package: "ms", Results: []model.Result{
		{Release: model.Release{Version: "1.0.0"}, Verdict: model.Unaffected}}})
	f.Close()
	if code, out, e := call("show", "r.json"); code != 0 || !strings.Contains(out, "npm:ms") {
		t.Errorf("%d %s %s", code, out, e)
	}
	if code, _, _ := call("show", "r.json", "--release", "2.0.0"); code != exitUsage {
		t.Error("a release that is not there was shown")
	}
	if code, out, e := call("show", "r.json", "--osv", "-"); code != 0 || !strings.HasPrefix(out, "{") {
		t.Errorf("%d %s %s", code, out, e)
	}
}
