package report

import (
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kubaleroy/whichver/internal/model"
)

var (
	update  = flag.Bool("update", false, "rewrite the golden files")
	htmlDir = flag.String("html", "", "also write the HTML fixtures to this directory, for looking at them")
)

type writer func(io.Writer, *model.Report) error

func plain(w io.Writer, r *model.Report) error { return Terminal(w, r, TermOptions{}) }

func render(t *testing.T, f writer, r *model.Report) string {
	t.Helper()
	var b bytes.Buffer
	if err := f(&b, r); err != nil {
		t.Fatal(err)
	}
	// Go versions differ in whether JSON spells out U+FFFD. Both are the same text.
	return strings.ReplaceAll(b.String(), `\ufffd`, "\uFFFD")
}

func TestGolden(t *testing.T) {
	formats := []struct {
		ext string
		f   writer
	}{{"txt", plain}, {"md", Markdown}, {"osv.json", OSV}, {"ghsa.txt", GHSA}}
	for _, fx := range fixtures {
		for _, f := range formats {
			t.Run(fx.name+"."+f.ext, func(t *testing.T) {
				got := render(t, f.f, fx.make())
				file := filepath.Join("testdata", fx.name+"."+f.ext)
				if *update {
					os.MkdirAll("testdata", 0o755)
					if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				if got != string(want) {
					t.Errorf("differs from %s (run with -update after checking):\n%s", file, got)
				}
			})
		}
	}
}

// inert fails when s holds anything that could drive a terminal or hide text.
func inert(t *testing.T, s string) {
	t.Helper()
	if !utf8.ValidString(s) {
		t.Error("invalid UTF-8")
	}
	for i, r := range s {
		if r != '\n' && r != '\t' && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Zl, unicode.Zp) {
			t.Fatalf("character %U at byte %d", r, i)
		}
	}
}

func TestHostileTextIsInertEverywhere(t *testing.T) {
	release := func(w io.Writer, r *model.Report) error { return Release(w, r.Results[1]) }
	verbose := func(w io.Writer, r *model.Report) error { return Terminal(w, r, TermOptions{Verbose: true, Width: 60}) }
	for name, f := range map[string]writer{"terminal": plain, "verbose": verbose, "html": HTML, "markdown": Markdown, "osv": OSV, "ghsa": GHSA, "json": JSON, "release": release} {
		t.Run(name, func(t *testing.T) { inert(t, render(t, f, hostile())) })
	}
}

func TestMarkdownKeepsForeignTextInCode(t *testing.T) {
	md := render(t, Markdown, hostile())
	// Remove code the way CommonMark reads it; no foreign text may remain.
	var out []string
	closing := ""
	for _, l := range strings.Split(md, "\n") {
		ticks := l[:len(l)-len(strings.TrimLeft(l, "`"))]
		switch {
		case closing != "":
			if len(ticks) >= len(closing) && strings.TrimSpace(l) == ticks {
				closing = ""
			}
		case len(ticks) >= 3 && !strings.Contains(l[len(ticks):], "`"):
			closing = ticks
		default:
			out = append(out, dropSpans(l))
		}
	}
	if closing != "" {
		t.Error("a code block is left open")
	}
	rest := strings.Join(out, "\n")
	for _, bad := range []string{"@", "octocat", "#1", "<script", "<img", "javascript", "heading", "evil"} {
		if strings.Contains(rest, bad) {
			t.Errorf("%q is outside code:\n%s", bad, rest)
		}
	}
	if strings.Count(rest, "<details>") != 1 || strings.Count(rest, "</details>") != 1 {
		t.Error("the details element is broken")
	}
	for _, l := range strings.Split(md, "\n") {
		if strings.HasPrefix(l, "| ") && strings.Count(strings.ReplaceAll(l, `\|`, ""), "|") != 3 {
			t.Errorf("table row has extra cells: %s", l)
		}
	}
}

func dropSpans(l string) string {
	run := regexp.MustCompile("`+")
	for from := 0; ; {
		a := run.FindStringIndex(l[from:])
		if a == nil {
			return l
		}
		start, end := from+a[0], from+a[1]
		closed := false
		for _, b := range run.FindAllStringIndex(l[end:], -1) {
			if b[1]-b[0] == end-start {
				l = l[:start] + "CODE" + l[end+b[1]:]
				from, closed = start+4, true
				break
			}
		}
		if !closed {
			from = end
		}
	}
}

func TestMarkdownFitsAnIssue(t *testing.T) {
	r := huge()
	r.ReproSource = strings.Repeat("x = 1\n", 20000)
	if n := len(render(t, Markdown, r)); n > 65000 {
		t.Errorf("%d bytes; GitHub accepts 65536 characters", n)
	}
}

func TestHTMLIsSelfContained(t *testing.T) {
	for _, fx := range fixtures {
		h := render(t, HTML, fx.make())
		if *htmlDir != "" {
			if err := os.WriteFile(filepath.Join(*htmlDir, fx.name+".html"), []byte(h), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if n := strings.Count(h, "<script"); n != 2 {
			t.Errorf("%s: %d script elements, want 2", fx.name, n)
		}
		for _, bad := range []string{"ZgotmplZ", "<img", `href="javascript`, "@import", "url("} {
			if strings.Contains(h, bad) {
				t.Errorf("%s: contains %q", fx.name, bad)
			}
		}
		if m := regexp.MustCompile(`(?:src|href)="(?:https?:)?//[^"]*"`).FindAllString(h, -1); len(m) > 1 {
			t.Errorf("%s: more links than the advisory: %v", fx.name, m)
		}
	}
}

func TestHTMLStaysSmall(t *testing.T) {
	r := huge()
	for i := range r.Results {
		r.Results[i].Attempts = []model.Attempt{{Output: strings.Repeat("é", 32<<10)}, {Output: strings.Repeat("é", 32<<10)}}
	}
	if n := len(render(t, HTML, r)); n > 8<<20 {
		t.Errorf("page has %d bytes", n)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	for _, fx := range fixtures {
		first := render(t, JSON, fx.make())
		r, err := ReadJSON(strings.NewReader(first))
		if err != nil {
			t.Fatalf("%s: %v", fx.name, err)
		}
		if second := render(t, JSON, r); second != first {
			t.Errorf("%s: changes on the second round", fx.name)
		}
		if want := fx.make(); fx.name != "hostile" && len(want.Intervals) > 0 && !reflect.DeepEqual(r, want) {
			t.Errorf("%s: not equal after reading back", fx.name)
		}
	}
}

func TestReadJSONRejects(t *testing.T) {
	for in, want := range map[string]string{
		"":                         "not a whichver report",
		"[]":                       "not a whichver report",
		`{"schema":1} {}`:          "not a whichver report",
		`{"results":[]}`:           "no schema",
		`{"schema":2}`:             "newer whichver",
		`{"schema":0}`:             "expected 1",
		`{"schema":1,"results":3}`: "not a valid",
		`{"schema":1,"results":[{"version":"1","verdict":"fine"}]}`:                          "invalid verdict",
		`{"schema":1,"results":[{"version":"1","verdict":"unknown","inferred":"affected"}]}`: "invalid verdict",
		`{"schema":1,"results":[{"verdict":"unknown"}]}`:                                     "no version",
	} {
		if _, err := ReadJSON(strings.NewReader(in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", in, err, want)
		}
	}
}

func TestOSVShape(t *testing.T) {
	r := backports()
	r.Results = append(r.Results, rel(99, "5.0.0", 'X'))
	r.Intervals = append(r.Intervals, model.Interval{Introduced: "5.0.0", LastAffected: "5.0.0"})
	r.Ecosystem = "go"
	for i := range r.Intervals {
		r.Intervals[i].Introduced = "v" + r.Intervals[i].Introduced
	}
	var out struct{ Affected []osvAffected }
	if err := json.Unmarshal([]byte(render(t, OSV, r)), &out); err != nil {
		t.Fatal(err)
	}
	a := out.Affected[0]
	if a.Package.Ecosystem != "Go" || len(a.Ranges) != 2 || a.Ranges[0].Type != "SEMVER" {
		t.Fatalf("%+v", a)
	}
	for _, rg := range a.Ranges {
		fixed, last := false, false
		for _, e := range rg.Events {
			fixed = fixed || e.Fixed != ""
			last = last || e.LastAffected != ""
			if strings.HasPrefix(e.Introduced, "v") {
				t.Error("Go version with a v")
			}
		}
		if fixed == last {
			t.Errorf("one range needs either fixed or last_affected: %+v", rg)
		}
	}
}

func TestTerminalWidth(t *testing.T) {
	for _, width := range []int{40, 80, 200} {
		for _, fx := range fixtures {
			if fx.name == "hostile" {
				continue
			}
			out := render(t, func(w io.Writer, r *model.Report) error { return Terminal(w, r, TermOptions{Width: width}) }, fx.make())
			for _, l := range strings.Split(out, "\n") {
				if n := utf8.RuneCountInString(l); n > width {
					t.Errorf("%s at %d: %d columns: %s", fx.name, width, n, l)
				}
			}
		}
	}
}

func TestColourOnlyAddsEscapes(t *testing.T) {
	for _, fx := range fixtures {
		coloured := render(t, func(w io.Writer, r *model.Report) error { return Terminal(w, r, TermOptions{Color: true}) }, fx.make())
		if got := regexp.MustCompile("\x1b\\[[0-9;]*m").ReplaceAllString(coloured, ""); got != render(t, plain, fx.make()) {
			t.Errorf("%s: text differs with colour", fx.name)
		}
	}
}

func TestOddVerdictsAreUnknown(t *testing.T) {
	r := build("npm", "odd", "1.0 ..")
	r.Results[0].Verdict = "fine"
	r.Results[1] = model.Result{Release: model.Release{Version: "1.0.1"}, Verdict: model.Skipped}
	out := render(t, plain, r)
	if !strings.HasPrefix(out, "No answer: none of the 2 releases") {
		t.Error(out)
	}
}

func TestRelease(t *testing.T) {
	x := unknowns().Results[25]
	x.Attempts[0].Output = "one\r\ntwo\x1b[2J\n"
	var b bytes.Buffer
	if err := Release(&b, x); err != nil {
		t.Fatal(err)
	}
	want := `0.3.3 is unknown: the script was still running at the time limit
Published 2019-10-15

Attempt 1 of 2 in node22: unknown: the script was still running at the time limit
Ended at the run step after 1m0s, stopped at the time limit.
Output:
  | one
  | two

Attempt 2 of 2 in node8: unknown: the script was still running at the time limit
Ended at the run step after 1m0s, stopped at the time limit.
It printed nothing.
`
	if b.String() != want {
		t.Errorf("got:\n%s", b.String())
	}
}

func TestProgressPlain(t *testing.T) {
	now := day0
	var b bytes.Buffer
	p := newProgress(&b, false, 40, func() time.Time { return now })
	p.Status("pulling node:22\x1b[2J")
	for i := range 40 {
		now = now.Add(2 * time.Second)
		p.Status("running")
		p.Update(rel(i, "1.0.0", "X..?"[i%4]))
	}
	p.Done()
	p.Done()
	out := b.String()
	inert(t, out)
	if n := strings.Count(out, "\n"); n < 8 || n > 16 {
		t.Errorf("%d lines:\n%s", n, out)
	}
	if !strings.HasPrefix(out, "pulling node:22\n") || !strings.HasSuffix(out, "40 of 40 releases done: 10 affected, 20 not affected, 10 unknown in 1m20s\n") {
		t.Error(out)
	}
}

func TestProgressTTY(t *testing.T) {
	t.Setenv("COLUMNS", "60")
	now := day0
	var b bytes.Buffer
	p := newProgress(&b, true, 10, func() time.Time { return now })
	for i := range 5 {
		now = now.Add(20 * time.Second)
		p.Update(rel(i, "1.0.0", 'X'))
	}
	p.Status("running 1.0.5 in node22 " + strings.Repeat("long ", 20))
	p.draw()
	want := "\r\x1b[?7l\x1b[2K[########--------] 5/10  5 affected  1m40s, about 1m40s le…\x1b[?7h"
	if b.String() != want {
		t.Errorf("%q", b.String())
	}
	p.Done()
	if !strings.HasSuffix(b.String(), "\r\x1b[2K") {
		t.Error("the live line is left behind")
	}
}

func TestProgressConcurrent(t *testing.T) {
	p := NewProgress(io.Discard, true, 100)
	done := make(chan bool)
	for range 4 {
		go func() {
			for i := range 25 {
				p.Status("x")
				p.Update(rel(i, "1.0.0", '.'))
			}
			done <- true
		}()
	}
	for range 4 {
		<-done
	}
	p.Done()
	p.Update(model.Result{})
}

func TestRangeSaysWhatWasLeftOut(t *testing.T) {
	r := &model.Report{Schema: 1, Ecosystem: "npm", Package: "p",
		Results:   []model.Result{{Release: model.Release{Version: "1.0.0"}, Verdict: model.Affected}},
		Intervals: []model.Interval{{Introduced: "1.0.0", LastAffected: "1.0.0", OlderUntested: true, NewerUntested: true}}}
	var term, ghsa strings.Builder
	if err := Terminal(&term, r, TermOptions{Width: 100}); err != nil {
		t.Fatal(err)
	}
	if err := GHSA(&ghsa, r); err != nil {
		t.Fatal(err)
	}
	if s := term.String(); strings.Contains(s, "no fixed release") || !strings.Contains(s, "newer releases not tested") || !strings.Contains(s, "may start before 1.0.0") {
		t.Error(s)
	}
	if s := ghsa.String(); strings.Contains(s, "None") {
		t.Error(s)
	}
}
