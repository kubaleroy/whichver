package report

import (
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/kubaleroy/whichver/internal/model"
)

// code puts clean one-line text in a code span. Inside one, GitHub does not
// ping people, link issues or read HTML, so all foreign text goes through here.
func code(s string) string {
	if s = clean(s); s == "" {
		return "(empty)"
	}
	ticks := strings.Repeat("`", longest(s, '`')+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return ticks + s + ticks
}

// cellCode is code for table cells, where GitHub reads "|" even in code spans.
func cellCode(s string) string { return strings.ReplaceAll(code(s), "|", `\|`) }

var plainNote = regexp.MustCompile(`^[A-Za-z0-9 .,:()+-]*$`)

// note is one of our own sentences. It may hold version strings, so it is
// left out of a code span only when nothing in it can mean something to GitHub.
func note(s string) string {
	if plainNote.MatchString(s) && !strings.Contains(strings.ToLower(s), "www.") && !strings.Contains(strings.ToLower(s), "gh-") {
		return s
	}
	return code(s)
}

func longest(s string, c rune) int {
	best, n := 0, 0
	for _, r := range s {
		if r == c {
			n++
			best = max(best, n)
		} else {
			n = 0
		}
	}
	return best
}

// fence puts text in a code block that the text cannot close.
func fence(lang, s string) string {
	f := strings.Repeat("`", max(3, longest(s, '`')+1))
	return f + lang + "\n" + strings.TrimRight(s, "\n") + "\n" + f + "\n"
}

func codeList(items []string, max int) string {
	more := ""
	if len(items) > max {
		more = fmt.Sprintf(" and %d more", len(items)-max)
		items = items[:max]
	}
	out := make([]string, len(items))
	for i, s := range items {
		out[i] = code(s)
	}
	return strings.Join(out, ", ") + more
}

// Markdown writes text ready to paste into a GitHub issue, advisory or PR.
func Markdown(w io.Writer, r *model.Report) error {
	v := newView(r)
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }

	p("### Affected versions of %s\n\n", code(v.Name))
	if len(v.Ranges) > 0 {
		p("| Affected | First fixed release |\n| --- | --- |\n")
		for _, x := range v.Ranges {
			fixed := "none"
			if x.Fixed != "" {
				fixed = cellCode(x.Fixed)
			}
			p("| %s | %s |\n", cellCode(x.Text), fixed)
		}
		p("\n")
		for _, x := range v.Ranges {
			for _, n := range x.Notes {
				p("- %s: %s\n", code(x.Text), note(n))
			}
		}
		p("\n")
	} else if v.Count[model.Affected] > 0 {
		p("%s\n\n", code(v.Headline))
	} else {
		p("**%s**\n\n", v.Headline)
	}
	if v.Summary != "" {
		p("%s\n", v.Summary)
	}
	for _, n := range v.Notes {
		p("\n%s\n", n)
	}

	if a := v.Advisory; a != nil {
		id := code(a.ID)
		if plainID.MatchString(a.ID) {
			id = a.ID
		}
		if a.URL != "" && !strings.ContainsAny(a.URL, "()<>\\[]`\"' ") {
			id = "[" + id + "](" + a.URL + ")"
		}
		p("\n### Compared with %s\n\n", id)
		if a.MissedN > 0 {
			p("**%s** %s\n\n", a.Verdict, codeList(a.Missed, 200))
		} else {
			p("%s\n\n", a.Verdict)
		}
		if a.OverclaimedN > 0 {
			p("%s %s\n\n", a.OverText(), codeList(a.Overclaimed, 60))
		}
		if a.UnverifiedN > 0 {
			p("%s %s\n\n", a.UnverifiedText(), codeList(a.Unverified, 30))
		}
		p("The advisory says: %s\n", code(a.Claims))
	}

	if len(v.Lines) > 0 {
		rows := mapRows(v, 100, false, func(_, s string) string { return s })
		if len(rows) > 150 {
			rows = append(rows[:150], fmt.Sprintf("and %d more rows", len(rows)-150))
		}
		for i := range rows {
			rows[i] = strings.TrimRight(rows[i], " ")
		}
		p("\n### Every release\n\n%s\n%s.\n", fence("text", strings.Join(rows, "\n")), strings.Replace(legendMD(v), "Key: ", "", 1))
	}

	if len(v.Unknown) > 0 {
		p("\n### Could not be determined: %s\n\n", releases(v.Count[model.Unknown]))
		for i, g := range v.Unknown {
			if i == 15 {
				rest := 0
				for _, g := range v.Unknown[i:] {
					rest += g.N
				}
				p("- %s for %d other reasons\n", releases(rest), len(v.Unknown)-i)
				break
			}
			p("- %s: %s. %s\n", releases(g.N), code(g.Reason), codeList(g.Versions, 12))
		}
	}

	if src := strings.TrimSpace(cleanBlock(r.ReproSource)); src != "" {
		const most = 16000
		note := ""
		if len(src) > most {
			src = strings.ToValidUTF8(src[:most], "")
			note = "\nThe rest of the script is left out here.\n"
		}
		p("\n<details>\n<summary>Reproducer</summary>\n\n%s\n%s%s</details>\n", code(r.Reproducer), "\n"+fence("", src), note)
	}
	p("\n%s\n", mdHow(r))
	_, err := io.WriteString(w, b.String())
	return err
}

func legendMD(v *view) string {
	s := legend(v)
	for _, g := range []string{"X", "x", ".", ":", "-", "?"} {
		s = strings.Replace(s, " "+g+" ", " `"+g+"` ", 1)
	}
	return s
}

// mdHow is how, with the tool's name (the only foreign text in it) in code.
func mdHow(r *model.Report) string {
	c := *r
	c.Tool = ""
	s := how(&c)
	if t := clean(r.Tool); t != "" {
		s = strings.Replace(s, "Made", "Made by "+code(t), 1)
	}
	return s
}
