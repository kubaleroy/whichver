package report

import (
	"bufio"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/kubaleroy/whichver/internal/model"
)

// TermOptions controls Terminal.
type TermOptions struct {
	Color   bool // use ANSI colours; verdicts are readable without them
	Width   int  // columns; 0 means 80
	Verbose bool // do not shorten anything, and list every release
}

const (
	red    = "1;31"
	green  = "32"
	yellow = "33"
	bold   = "1"
	dim    = "2"
)

// glyph is the one-letter form of a verdict in version maps.
func glyph(c cell) string {
	switch c.Verdict {
	case model.Affected:
		if c.Inferred {
			return "x"
		}
		return "X"
	case model.Unaffected:
		if c.Inferred {
			return ":"
		}
		return "."
	case model.Absent:
		return "-"
	}
	return "?"
}

func tint(v model.Verdict) string {
	switch v {
	case model.Affected:
		return red
	case model.Unaffected:
		return green
	case model.Absent:
		return dim
	}
	return yellow
}

type term struct {
	w   *bufio.Writer
	opt TermOptions
}

func (t *term) paint(code, s string) string {
	if !t.opt.Color || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (t *term) line(s string) { t.w.WriteString(s + "\n") }

// text writes a paragraph, wrapped and indented, in one colour.
func (t *term) text(code, indent, s string) {
	for _, l := range wrap(s, t.opt.Width-len(indent)) {
		t.line(indent + t.paint(code, l))
	}
}

func (t *term) head(s string) {
	t.line("")
	t.line(t.paint(bold, s))
}

func (t *term) max(n int) int {
	if t.opt.Verbose {
		return 0
	}
	return n
}

// wrap breaks s at spaces so that lines fit width; longer words are split.
func wrap(s string, width int) []string {
	if width < 20 {
		width = 20
	}
	var out []string
	cur, n := "", 0
	for _, word := range strings.Fields(s) {
		for l := utf8.RuneCountInString(word); ; l = utf8.RuneCountInString(word) {
			if n > 0 && n+1+l <= width {
				cur += " " + word
				n += 1 + l
				break
			}
			if n > 0 {
				out = append(out, cur)
				cur, n = "", 0
			}
			if l <= width {
				cur, n = word, l
				break
			}
			rs := []rune(word)
			out = append(out, string(rs[:width]))
			word = string(rs[width:])
		}
	}
	if n > 0 {
		out = append(out, cur)
	}
	return out
}

// Terminal writes the report for a person at a terminal.
func Terminal(w io.Writer, r *model.Report, opt TermOptions) error {
	if opt.Width <= 0 {
		opt.Width = 80
	}
	opt.Width = max(opt.Width, 40)
	v := newView(r)
	t := &term{bufio.NewWriter(w), opt}

	t.answer(v)
	for _, n := range v.Notes {
		t.text(dim, "", n)
	}
	if v.Advisory != nil {
		t.advisory(v.Advisory)
	}
	if len(v.Lines) > 0 {
		t.head("Releases, oldest to newest on each line")
		for _, l := range mapRows(v, opt.Width, opt.Verbose, t.paint) {
			t.line("  " + l)
		}
		t.text("", "  ", legend(v))
	}
	if len(v.Unknown) > 0 {
		t.head(fmt.Sprintf("Could not be determined: %s", releases(v.Count[model.Unknown])))
		max := t.max(6)
		for i, g := range v.Unknown {
			if max > 0 && i == max {
				rest := 0
				for _, g := range v.Unknown[i:] {
					rest += g.N
				}
				t.text(yellow, "  ", fmt.Sprintf("%s for %d other reasons.", releases(rest), len(v.Unknown)-i))
				break
			}
			t.text(yellow, "  ", fmt.Sprintf("%s: %s", releases(g.N), g.Reason))
			t.text("", "    ", limit(g.Versions, t.max(8)))
		}
	}
	if opt.Verbose && len(r.Results) > 0 {
		t.table(r)
	}
	t.line("")
	t.text(dim, "", how(r))
	return t.w.Flush()
}

func (t *term) answer(v *view) {
	if len(v.Ranges) == 0 {
		code := bold
		switch {
		case v.Count[model.Affected] > 0:
			code = red
		case v.Count[model.Unaffected] == 0 || v.Count[model.Unknown] > 0:
			code = yellow
		case v.Total > 0:
			code = green
		}
		t.text(code, "", v.Headline)
	}
	wide := 0
	for _, r := range v.Ranges {
		wide = max(wide, utf8.RuneCountInString(r.Text))
	}
	const lead = "Affected: "
	for i, r := range v.Ranges {
		p := lead
		if i > 0 {
			p = strings.Repeat(" ", len(lead))
		}
		fix := t.paint(green, r.FixText())
		if r.Fixed == "" {
			fix = t.paint(yellow, r.FixText())
		}
		if len(lead)+wide+3+len(r.FixText()) <= t.opt.Width {
			pad := strings.Repeat(" ", wide-utf8.RuneCountInString(r.Text)+3)
			t.line(t.paint(bold, p) + t.paint(red, r.Text) + pad + fix)
		} else {
			t.line(t.paint(bold, p) + t.paint(red, r.Text))
			t.line(strings.Repeat(" ", len(lead)) + fix)
		}
		for _, n := range r.Notes {
			t.text(yellow, strings.Repeat(" ", len(lead)), n)
		}
	}
	t.line("")
	t.text(bold, "", v.Name)
	t.text("", "", v.Summary)
}

func (t *term) advisory(a *advisoryView) {
	t.head("Published advisory " + a.ID)
	if a.MissedN > 0 {
		t.text(red, "  ", a.Verdict+" "+limit(a.Missed, t.max(30)))
	} else if a.Agrees {
		t.text(green, "  ", a.Verdict)
	} else {
		t.text(yellow, "  ", a.Verdict)
	}
	if a.OverclaimedN > 0 {
		t.text(yellow, "  ", a.OverText()+" "+limit(a.Overclaimed, t.max(12)))
	}
	if a.UnverifiedN > 0 {
		t.text("", "  ", a.UnverifiedText()+" "+limit(a.Unverified, t.max(8)))
	}
	t.text(dim, "  ", "It says: "+a.Claims)
	if a.URL != "" {
		t.text(dim, "  ", a.URL)
	}
}

// mapRows draws one row per release line with one letter per release. When
// there are many lines, neighbours that are the same all through share a row.
func mapRows(v *view, width int, all bool, paint func(code, s string) string) []string {
	lines := v.Lines
	if !all && len(lines) > 20 {
		lines = mergeLines(lines)
	}
	label := 0
	for _, l := range lines {
		label = max(label, utf8.RuneCountInString(l.Name))
	}
	long := 0
	for _, l := range lines {
		long = max(long, len(l.Cells))
	}
	const minOutcome = 30
	perRow := min(max(width-2-label-2-3-minOutcome, 10), max(long, 1))
	var out []string
	for _, l := range lines {
		for i := 0; i < len(l.Cells); i += perRow {
			part := l.Cells[i:min(i+perRow, len(l.Cells))]
			var b strings.Builder
			name := ""
			if i == 0 {
				name = l.Name
			}
			b.WriteString(name + strings.Repeat(" ", label-utf8.RuneCountInString(name)+2))
			for j := 0; j < len(part); { // one colour change per run of equal cells
				k := j
				s := ""
				for k < len(part) && part[k].Verdict == part[j].Verdict {
					s += glyph(part[k])
					k++
				}
				b.WriteString(paint(tint(part[j].Verdict), s))
				j = k
			}
			if i == 0 {
				b.WriteString(strings.Repeat(" ", perRow-len(part)+3))
				code := map[string]string{"affected": red, "fixed": bold, "unknown": yellow}[l.Tone]
				b.WriteString(paint(code, cut(l.Outcome, max(width-2-label-2-perRow-3, 8))))
			}
			out = append(out, b.String())
		}
	}
	return out
}

func mergeLines(in []lineView) []lineView {
	uniform := func(l lineView) bool {
		for _, c := range l.Cells {
			if c.Verdict != l.Cells[0].Verdict {
				return false
			}
		}
		return true
	}
	var out []lineView
	for i := 0; i < len(in); {
		j := i + 1
		if uniform(in[i]) {
			for j < len(in) && uniform(in[j]) && in[j].Cells[0].Verdict == in[i].Cells[0].Verdict {
				j++
			}
		}
		l := in[i]
		if j-i > 1 {
			l = lineView{Name: in[i].Name + " to " + in[j-1].Name, Tone: in[i].Tone, Outcome: in[i].Outcome}
			for _, x := range in[i:j] {
				l.Cells = append(l.Cells, x.Cells...)
			}
			if in[i].Cells[0].Verdict == model.Unknown {
				l.Outcome = "unknown"
			}
		}
		out = append(out, l)
		i = j
	}
	return out
}

// legend explains the letters that the map uses.
func legend(v *view) string {
	has := map[string]bool{}
	for _, l := range v.Lines {
		for _, c := range l.Cells {
			has[glyph(c)] = true
		}
	}
	var s []string
	for _, e := range [][2]string{
		{"X", "affected"}, {"x", "affected, not run"}, {".", "not affected"}, {":", "not affected, not run"},
		{"-", "feature absent"}, {"?", "unknown"},
	} {
		if has[e[0]] {
			s = append(s, e[0]+" "+e[1])
		}
	}
	return "Key: " + strings.Join(s, "; ")
}

func (t *term) table(r *model.Report) {
	t.head("Every release")
	wv, wr := 0, 0
	for _, x := range r.Results {
		wv = max(wv, utf8.RuneCountInString(cleanTo(x.Version, 30)))
		wr = max(wr, utf8.RuneCountInString(cleanTo(x.Runtime, 16)))
	}
	pad := func(s string, n int) string {
		return s + strings.Repeat(" ", max(n-utf8.RuneCountInString(s), 0))
	}
	for _, x := range r.Results {
		c := cell{Verdict: effective(x), Inferred: x.Verdict == model.Skipped}
		why := x.Reason
		if x.Verdict == model.Skipped {
			why = "not run"
		}
		s := fmt.Sprintf("  %s %s  %s  %s  %s", t.paint(tint(c.Verdict), glyph(c)), pad(cleanTo(x.Version, 30), wv),
			t.paint(tint(c.Verdict), pad(verdictLabel(c.Verdict), 14)), pad(dateOf(x.Published), 10), pad(cleanTo(x.Runtime, 16), wr))
		used := 4 + wv + 2 + 14 + 2 + 10 + 2 + wr
		if rest := t.opt.Width - used - 2; rest > 8 {
			s += "  " + cut(clean(why), rest)
		}
		t.line(strings.TrimRight(s, " "))
	}
}
