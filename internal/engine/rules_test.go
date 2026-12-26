package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/sandbox"
)

func rule(t *testing.T, v model.Verdict, s string) Rule {
	t.Helper()
	r, err := ParseRule(v, s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDecide(t *testing.T) {
	a, u := model.Affected, model.Unaffected
	for _, c := range []struct {
		name   string
		o      sandbox.Outcome
		rules  []Rule
		want   model.Verdict
		reason string
	}{
		{"marker", sandbox.Outcome{Stdout: []byte("noise\nwhichver: affected __proto__ polluted\r\n")}, nil, a, "__proto__ polluted"},
		{"marker without reason", say("absent"), nil, model.Absent, "the script printed absent"},
		{"marker beats a crash after it", sandbox.Outcome{ExitCode: 1, Stdout: []byte("whichver: unaffected\n")}, nil, u, ""},
		{"same marker twice", sandbox.Outcome{Stdout: []byte("whichver: affected a\nwhichver: affected b\n")}, nil, a, "a"},
		{"two markers", sandbox.Outcome{Stdout: []byte("whichver: affected\nwhichver: unaffected\n")}, nil, model.Unknown, "the run gave contradictory answers"},
		{"marker inside a line", sandbox.Outcome{Stdout: []byte("I print whichver: affected\n")}, nil, model.Unknown, ""},
		{"longer word", sandbox.Outcome{Stdout: []byte("whichver: affectedness\n")}, nil, model.Unknown, ""},
		{"marker on stderr", sandbox.Outcome{Stderr: []byte("whichver: affected\n")}, nil, model.Unknown, ""},
		{"nothing", sandbox.Outcome{}, nil, model.Unknown, "the script ended without giving a verdict"},
		{"node crash with a code", sandbox.Outcome{ExitCode: 1, Stderr: []byte("node:internal/modules/cjs/loader:761\n      throw e;\n      ^\n\nError [ERR_PACKAGE_PATH_NOT_EXPORTED]: No \"exports\" main defined\n    at exportsNotFound (node:internal:315:10) {\n  code: 'ERR_PACKAGE_PATH_NOT_EXPORTED'\n}\n\nNode.js v24.24.0\n")}, nil, model.Unknown, "the script crashed: Error [ERR_PACKAGE_PATH_NOT_EXPORTED]: No \"exports\" main defined"},
		{"node throws a plain error", sandbox.Outcome{ExitCode: 1, Stderr: []byte("/work/repro/a.js:3\nthrow new Error('x');\n^\n\nError: x\n    at Module._compile (a:1)\n\nNode.js v24.24.0\n")}, nil, model.Unknown, "the script crashed: Error: x"},
		{"crash", sandbox.Outcome{ExitCode: 1, Stderr: []byte("Traceback\n  x\nImportError: no module\n")}, nil, model.Unknown, "the script crashed: ImportError: no module"},
		{"timeout", sandbox.Outcome{TimedOut: true, ExitCode: 137}, nil, model.Unknown, "the script ran out of time"},
		{"timeout rule", sandbox.Outcome{TimedOut: true, ExitCode: 137}, []Rule{rule(t, a, "timeout"), rule(t, u, "exit=137")}, a, "matched timeout"},
		{"exit rule", sandbox.Outcome{ExitCode: 3}, []Rule{rule(t, a, "exit = 3"), rule(t, u, "exit=0")}, a, "matched exit = 3"},
		{"exit not", sandbox.Outcome{ExitCode: 3}, []Rule{rule(t, a, "exit!=0")}, a, ""},
		{"rule against marker", say("unaffected"), []Rule{rule(t, a, "exit=0")}, model.Unknown, ""},
		{"line anchors", sandbox.Outcome{Stdout: []byte("a\nPWNED\nb")}, []Rule{rule(t, a, "stdout~^PWNED$")}, a, ""},
		{"stderr only", sandbox.Outcome{Stdout: []byte("PWNED")}, []Rule{rule(t, a, "stderr~PWNED")}, model.Unknown, ""},
		{"output", sandbox.Outcome{Stderr: []byte("PWNED")}, []Rule{rule(t, a, "output~PWNED")}, a, ""},
	} {
		d := decide(c.o, c.rules)
		if d.verdict != c.want || c.reason != "" && d.reason != c.reason {
			t.Errorf("%s: got %s (%s)", c.name, d.verdict, d.reason)
		}
	}
	for _, s := range []string{"", "exit", "exit=", "exit=x", "exit=300", "exit=-1", "stdin~x", "stdout~(", "stdout~", "stdout~.*", "Timeout"} {
		if _, err := ParseRule(a, s); err == nil {
			t.Errorf("rule %q was accepted", s)
		}
	}
}

func TestLoadReproducer(t *testing.T) {
	d := t.TempDir()
	write := func(n, s string) string {
		p := filepath.Join(d, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	r, err := LoadReproducer(write("poc.py", "#!/usr/bin/env python3\n# whichver: package = pypi:pyyaml\n#whichver: affected-if=stdout~a = b\n\nimport yaml\n# whichver: timeout = 5s\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range r.Settings {
		got = append(got, s.Key+"|"+s.Value)
	}
	if g := strings.Join(got, ";"); g != "package|pypi:pyyaml;affected-if|stdout~a = b" {
		t.Errorf("settings: %s", g)
	}
	r, err = LoadReproducer(write("poc.js", "/*\n * whichver: package = npm:x\n */\n'use strict';\n// whichver: with = y@1 \nrequire('x')"), "")
	if err != nil || len(r.Settings) != 2 || r.Settings[1].Value != "y@1" {
		t.Errorf("%v %+v", err, r.Settings)
	}
	write("dir/a.js", "// whichver: package = npm:a\n")
	write("dir/lib/b.js", "")
	if _, err := LoadReproducer(filepath.Join(d, "dir"), ""); err == nil {
		t.Error("a directory with two files needs --main")
	}
	r, err = LoadReproducer(filepath.Join(d, "dir"), "a.js")
	if err != nil || len(r.Files) != 2 || len(r.Settings) != 1 {
		t.Errorf("%v %+v", err, r)
	}
	if _, err := LoadReproducer(filepath.Join(d, "dir"), "../poc.js"); err == nil {
		t.Error("--main must stay inside the directory")
	}
	os.Symlink("/etc/passwd", filepath.Join(d, "dir", "link"))
	if _, err := LoadReproducer(filepath.Join(d, "dir"), "a.js"); err == nil {
		t.Error("a symlink in the directory was followed")
	}
}

func TestExitCodeOfAScriptThatNeverRan(t *testing.T) {
	for _, cond := range []string{"exit=1", "exit!=0"} {
		r, err := ParseRule(model.Affected, cond)
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range []string{"./poc.go:9:2: undefined: x\nerror: the script does not compile: ./poc.go:9:2: undefined: x\n",
			"error: TypeScript reproducers need Node.js 22 or later\n"} {
			if d := decide(sandbox.Outcome{ExitCode: 1, Stderr: []byte(msg)}, []Rule{r}); d.verdict != model.Unknown {
				t.Errorf("%s: %q gave %s", cond, msg, d.verdict)
			}
		}
		if d := decide(sandbox.Outcome{ExitCode: 1}, []Rule{r}); d.verdict != model.Affected {
			t.Errorf("%s: got %s", cond, d.verdict)
		}
	}
}
