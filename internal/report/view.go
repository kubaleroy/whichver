package report

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/ranges"
	"github.com/kubaleroy/whichver/internal/version"
)

// view is a report prepared for people. Every string in it is clean.
type view struct {
	Name     string // "npm:lodash"
	Headline string // the answer in one sentence, when there is no range to show
	Ranges   []rangeView
	Summary  string // how many releases, by verdict
	Notes    []string
	Advisory *advisoryView
	Lines    []lineView
	Unknown  []reasonView
	Total    int
	Count    map[model.Verdict]int
	Inferred int
}

type rangeView struct {
	Text  string // ">= 1.0.0, < 1.2.3"
	Fixed string
	Notes []string
	Open  bool // newer releases were left out
}

// FixText says what to upgrade to.
func (r rangeView) FixText() string {
	if r.Fixed == "" && r.Open {
		return "newer releases not tested"
	}
	if r.Fixed == "" {
		return "no fixed release"
	}
	return "fixed in " + r.Fixed
}

type advisoryView struct {
	ID, URL, Summary string
	Claims           string // what the advisory says, as ranges
	Verdict          string // one sentence: does it agree?
	Agrees           bool
	Missed           []string
	MissedN          int
	Overclaimed      []string
	OverclaimedN     int
	Unverified       []string
	UnverifiedN      int
}

type cell struct {
	Version  string
	Verdict  model.Verdict // one of the four real verdicts
	Inferred bool
	Index    int
}

type lineView struct {
	Name    string
	Cells   []cell
	Outcome string
	Tone    string // class of the outcome: affected, fixed, safe, unknown
}

type reasonView struct {
	Reason   string
	N        int
	Versions []string // consecutive releases are joined: "1.0.0 to 1.0.9"
}

// effective is Result.Effective, with anything unexpected treated as unknown.
func effective(r model.Result) model.Verdict {
	switch v := r.Effective(); v {
	case model.Affected, model.Unaffected, model.Absent:
		return v
	}
	return model.Unknown
}

func verdictLabel(v model.Verdict) string {
	switch v {
	case model.Affected:
		return "affected"
	case model.Unaffected:
		return "not affected"
	case model.Absent:
		return "feature absent"
	}
	return "unknown"
}

// ecoNames maps the CLI name of an ecosystem to its names elsewhere.
var ecoNames = map[string]struct {
	osv, ghsa string
	semver    bool // OSV range type SEMVER instead of ECOSYSTEM
	scheme    func() version.Scheme
}{
	"npm":       {"npm", "npm", true, version.SemVer},
	"crates.io": {"crates.io", "Rust", true, version.SemVer},
	"go":        {"Go", "Go", true, version.GoMod},
	"pypi":      {"PyPI", "pip", false, version.PEP440},
	"rubygems":  {"RubyGems", "RubyGems", false, version.Gem},
	"packagist": {"Packagist", "Composer", false, version.Composer},
}

var ecoAliases = map[string]string{
	"crates": "crates.io", "cargo": "crates.io", "rust": "crates.io",
	"golang": "go", "gomod": "go",
	"pip": "pypi", "python": "pypi",
	"gem": "rubygems", "gems": "rubygems", "ruby": "rubygems",
	"composer": "packagist", "php": "packagist",
}

func ecoKey(s string) string {
	s = strings.ToLower(s)
	if a, ok := ecoAliases[s]; ok {
		return a
	}
	return s
}

func lineOf(eco, v string) string {
	l := ""
	if e, ok := ecoNames[ecoKey(eco)]; ok {
		l = e.scheme().Line(v)
	}
	if l == "" {
		p := strings.SplitN(v, ".", 3)
		if len(p) > 2 {
			p = p[:2]
		}
		l = strings.Join(p, ".")
	}
	if l = cleanTo(l, 20); l == "" {
		l = "other"
	}
	return l
}

func newView(r *model.Report) *view {
	v := &view{
		Name:  clean(r.Ecosystem) + ":" + clean(r.Package),
		Total: len(r.Results),
		Count: map[model.Verdict]int{},
	}
	index := make(map[string]int, len(r.Results))
	for i, x := range r.Results {
		index[x.Version] = i
		v.Count[effective(x)]++
		if x.Verdict == model.Skipped && effective(x) != model.Unknown {
			v.Inferred++
		}
	}
	for _, iv := range r.Intervals {
		v.Ranges = append(v.Ranges, viewRange(iv, index))
	}
	v.lines(r)
	v.words(r, index)
	v.unknown(r)
	if r.Comparison != nil {
		v.Advisory = viewAdvisory(r.Comparison, index)
	}
	return v
}

func viewRange(iv model.Interval, index map[string]int) rangeView {
	rv := rangeView{Text: clean(ranges.Text(iv)), Fixed: clean(ranges.Patched(iv)), Open: iv.NewerUntested}
	first, okFirst := index[iv.Introduced]
	last, okLast := index[iv.LastAffected]
	var before, inside, after []string
	for _, u := range iv.Unknown {
		i, ok := index[u]
		switch {
		case ok && okFirst && i < first:
			before = append(before, u)
		case ok && okLast && i > last:
			after = append(after, u)
		default:
			inside = append(inside, u)
		}
	}
	if iv.FromStart && len(before) == 0 {
		rv.Notes = append(rv.Notes, fmt.Sprintf("It has been affected since the oldest release tested, %s.", clean(iv.Introduced)))
	} else if iv.FromStart {
		rv.Notes = append(rv.Notes, fmt.Sprintf("Nothing older than %s is proven safe: %s.", clean(iv.Introduced), undetermined(before, index)))
	} else if len(before) > 0 {
		rv.Notes = append(rv.Notes, fmt.Sprintf("The problem may start before %s: %s.", clean(iv.Introduced), undetermined(before, index)))
	}
	if iv.OlderUntested {
		rv.Notes = append(rv.Notes, fmt.Sprintf("The problem may start before %s: this run left out the releases before it.", clean(iv.Introduced)))
	}
	if len(inside) > 0 {
		rv.Notes = append(rv.Notes, fmt.Sprintf("Inside this range, %s.", undetermined(inside, index)))
	}
	if len(after) > 0 {
		if iv.Fixed != "" {
			rv.Notes = append(rv.Notes, fmt.Sprintf("The fix may be older than %s: %s.", clean(iv.Fixed), undetermined(after, index)))
		} else {
			rv.Notes = append(rv.Notes, fmt.Sprintf("After %s, %s, so they may be affected too.", clean(iv.LastAffected), undetermined(after, index)))
		}
	}
	if iv.NewerUntested {
		rv.Notes = append(rv.Notes, fmt.Sprintf("It may not end with %s: this run left out the releases after it.", clean(iv.LastAffected)))
	}
	return rv
}

func undetermined(vs []string, index map[string]int) string {
	return fmt.Sprintf("%s could not be determined (%s)", releases(len(vs)), limit(runs(vs, index), 6))
}

func releases(n int) string { return plural(n, "release", "releases") }

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// runs shortens a list of versions: four or more that directly follow each
// other among the tested releases become "first to last (n releases)".
func runs(vs []string, index map[string]int) []string {
	type item struct {
		v string
		i int
	}
	var known, other []item
	for _, v := range vs {
		if i, ok := index[v]; ok {
			known = append(known, item{v, i})
		} else {
			other = append(other, item{v, -1})
		}
	}
	sort.SliceStable(known, func(a, b int) bool { return known[a].i < known[b].i })
	var out []string
	for i := 0; i < len(known); {
		j := i + 1
		for j < len(known) && known[j].i == known[j-1].i+1 {
			j++
		}
		if j-i >= 4 {
			out = append(out, fmt.Sprintf("%s to %s (%d releases)", clean(known[i].v), clean(known[j-1].v), j-i))
		} else {
			for _, k := range known[i:j] {
				out = append(out, clean(k.v))
			}
		}
		i = j
	}
	for _, k := range other {
		out = append(out, clean(k.v))
	}
	return out
}

// limit joins at most max items and says how many were left out.
func limit(items []string, max int) string {
	if max <= 0 || len(items) <= max {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(items[:max], ", "), len(items)-max)
}

func (v *view) lines(r *model.Report) {
	at := map[string]int{}
	for i, x := range r.Results {
		name := lineOf(r.Ecosystem, x.Version)
		k, ok := at[name]
		if !ok {
			k = len(v.Lines)
			at[name] = k
			v.Lines = append(v.Lines, lineView{Name: name})
		}
		v.Lines[k].Cells = append(v.Lines[k].Cells, cell{
			Version: clean(x.Version), Verdict: effective(x),
			Inferred: x.Verdict == model.Skipped && effective(x) != model.Unknown, Index: i,
		})
	}
	for i := range v.Lines {
		v.Lines[i].describe()
	}
}

// describe says in a few words what happened on one release line.
func (l *lineView) describe() {
	var firstBad, lastBad, unknown, safeN, badN = -1, -1, 0, 0, 0
	flips, prev := 0, model.Verdict("")
	for i, c := range l.Cells {
		switch {
		case c.Verdict == model.Affected:
			badN++
			if firstBad < 0 {
				firstBad = i
			}
			lastBad = i
		case c.Verdict.Safe():
			safeN++
		default:
			unknown++
			continue
		}
		side := model.Unaffected
		if c.Verdict == model.Affected {
			side = model.Affected
		}
		if prev != "" && side != prev {
			flips++
		}
		prev = side
	}
	fixed := ""
	for i := lastBad + 1; lastBad >= 0 && i < len(l.Cells); i++ {
		if l.Cells[i].Verdict.Safe() {
			fixed = l.Cells[i].Version
			break
		}
	}
	safeBefore := false
	for i := 0; i < firstBad; i++ {
		safeBefore = safeBefore || l.Cells[i].Verdict.Safe()
	}
	switch {
	case badN == 0 && safeN == 0:
		l.Outcome, l.Tone = "unknown", "unknown"
		return
	case badN == 0:
		l.Outcome, l.Tone = "not affected", "safe"
	case safeN == 0:
		l.Outcome, l.Tone = "affected", "affected"
	case fixed != "":
		l.Outcome, l.Tone = "fixed in "+fixed, "fixed"
		if safeBefore {
			l.Outcome = "affected from " + l.Cells[firstBad].Version + ", " + l.Outcome
		}
	default:
		l.Outcome, l.Tone = "affected from "+l.Cells[firstBad].Version, "affected"
	}
	if flips > 2 {
		l.Outcome += ", with safe releases in between"
	}
	if unknown > 0 {
		l.Outcome += fmt.Sprintf(", %d unknown", unknown)
		if l.Tone == "safe" {
			l.Outcome, l.Tone = fmt.Sprintf("%d not affected, %d unknown", safeN, unknown), "unknown"
		}
	}
}

func (v *view) words(r *model.Report, index map[string]int) {
	bad, unknown := v.Count[model.Affected], v.Count[model.Unknown]
	safe := v.Count[model.Unaffected] + v.Count[model.Absent]
	switch {
	case v.Total == 0:
		v.Headline = "No releases were tested, so there is no answer."
		return
	case len(v.Ranges) > 0:
	case bad > 0:
		var vs []string
		for _, x := range r.Results {
			if effective(x) == model.Affected {
				vs = append(vs, x.Version)
			}
		}
		v.Headline = "Affected: " + strings.Join(runs(vs, index), ", ") + "."
	case unknown == v.Total:
		v.Headline = fmt.Sprintf("No answer: none of the %s could be determined.", releases(v.Total))
	case v.Count[model.Unaffected] == 0:
		// A misspelt name looks just like a feature that no release has.
		v.Headline = "No answer: the script found the feature in none of the releases. Check the name it looks for."
	case unknown > 0:
		v.Headline = fmt.Sprintf("No affected release was found, but %d of %s could not be determined.", unknown, releases(v.Total))
	default:
		v.Headline = fmt.Sprintf("No release is affected, out of %d.", v.Total)
		if v.Total == 1 {
			v.Headline = "The only release is not affected."
		}
	}
	if bad+unknown+v.Count[model.Absent] > 0 {
		v.Summary = summary(v.Total, bad, safe, v.Count[model.Absent], unknown)
	}
	if v.Inferred > 0 {
		v.Notes = append(v.Notes, fmt.Sprintf("Fast mode: %s not run. Their verdict is taken from the releases around them.",
			plural(v.Inferred, "release was", "releases were")))
	}
}

func summary(total, bad, safe, absent, unknown int) string {
	parts := []string{fmt.Sprintf("%d %s affected", bad, isAre(bad)), fmt.Sprintf("%d %s not", safe, isAre(safe))}
	if n := absent; n > 0 {
		parts[1] += fmt.Sprintf(" (in %d of them the feature does not exist)", n)
	}
	if unknown > 0 {
		parts = append(parts, fmt.Sprintf("%d could not be determined", unknown))
	}
	return fmt.Sprintf("Of %s, %s and %s.", releases(total), strings.Join(parts[:len(parts)-1], ", "), parts[len(parts)-1])
}

func (v *view) unknown(r *model.Report) {
	at := map[string]int{}
	groups := [][]string{}
	index := map[string]int{}
	for i, x := range r.Results {
		index[x.Version] = i
		if effective(x) != model.Unknown {
			continue
		}
		why := unknownReason(x)
		k, ok := at[why]
		if !ok {
			k = len(groups)
			at[why] = k
			groups = append(groups, nil)
			v.Unknown = append(v.Unknown, reasonView{Reason: why})
		}
		groups[k] = append(groups[k], x.Version)
	}
	for k := range v.Unknown {
		v.Unknown[k].N = len(groups[k])
		v.Unknown[k].Versions = runs(groups[k], index)
	}
	sort.SliceStable(v.Unknown, func(a, b int) bool { return v.Unknown[a].N > v.Unknown[b].N })
}

// unknownReason names why x proved nothing, without the parts that differ
// between releases, so that equal causes group together.
func unknownReason(x model.Result) string {
	why := x.Reason
	for i := len(x.Attempts) - 1; why == "" && i >= 0; i-- {
		why = x.Attempts[i].Reason
	}
	if len(x.Version) >= 3 {
		why = strings.ReplaceAll(why, x.Version, "<version>")
	}
	if why = strings.TrimRight(cleanTo(why, 160), ". "); why == "" {
		why = "no reason was recorded"
	}
	return why
}

var plainID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:._-]{0,63}$`)

func viewAdvisory(c *model.Comparison, index map[string]int) *advisoryView {
	a := &advisoryView{
		ID: cleanTo(c.ID, 64), Summary: cleanTo(c.Summary, 200),
		Claims: strings.Join(cleanAll(c.Ranges), " || "),
		Missed: runs(c.Missed, index), MissedN: len(c.Missed),
		Overclaimed: runs(c.Overclaimed, index), OverclaimedN: len(c.Overclaimed),
		Unverified: runs(c.Unverified, index), UnverifiedN: len(c.Unverified),
	}
	if u, err := url.Parse(c.URL); err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && clean(c.URL) == c.URL {
		a.URL = u.String()
	}
	if a.Claims == "" {
		a.Claims = "no version range"
	}
	switch {
	case a.MissedN > 0:
		a.Verdict = fmt.Sprintf("The advisory misses %s:", plural(a.MissedN, "affected release", "affected releases"))
	case a.OverclaimedN > 0:
		a.Verdict = "The advisory lists every release found to be affected."
	case c.Agreed > 0 && a.UnverifiedN == 0:
		a.Agrees = true
		a.Verdict = "The advisory is right about every release."
	case c.Agreed > 0:
		a.Agrees = true
		a.Verdict = fmt.Sprintf("The advisory is right about the %s that could be checked.", releases(c.Agreed))
	default:
		a.Verdict = "The advisory could not be checked."
	}
	return a
}

// OverText introduces the releases the advisory lists but the script cleared.
// A script tests one form of a bug, so it can prove a release affected, but it
// can not prove that an advisory is wrong to list one.
func (a *advisoryView) OverText() string {
	return fmt.Sprintf("The advisory also lists %s where this script did not reproduce the bug. Either the advisory is too wide, or the script misses a form of the bug:", releases(a.OverclaimedN))
}

// UnverifiedText introduces the releases that could not be compared.
func (a *advisoryView) UnverifiedText() string {
	return fmt.Sprintf("%s could not be checked against the advisory:", releases(a.UnverifiedN))
}

func dateOf(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

func duration(d time.Duration) string {
	switch {
	case d <= 0:
		return "0s"
	case d < time.Second:
		return d.Round(time.Millisecond).String()
	case d < 10*time.Second:
		return d.Round(100 * time.Millisecond).String()
	}
	return d.Round(time.Second).String()
}

// how says how the run was made, one fact per sentence.
func how(r *model.Report) string {
	s := "Made"
	if t := clean(r.Tool); t != "" {
		s += " by " + t
	}
	if d := dateOf(r.Started); d != "" {
		s += " on " + d
	}
	if r.Elapsed > 0 {
		s += " in " + duration(r.Elapsed)
	}
	s += "."
	switch r.Deps {
	case "release-date":
		s += " Each release ran with the dependencies that were current when it was published."
	case "latest":
		s += " Each release ran with the latest dependencies it accepts."
	}
	return s
}
