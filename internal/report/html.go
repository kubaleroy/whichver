package report

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"html/template"
	"io"
	"strings"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
)

var (
	//go:embed web/page.html
	pageHTML string
	//go:embed web/page.css
	pageCSS string
	//go:embed web/page.js
	pageJS string

	page = template.Must(template.New("page").Funcs(template.FuncMap{
		"class":    cellClass,
		"symbol":   symbol,
		"label":    verdictLabel,
		"releases": releases,
		"join":     func(s []string) string { return strings.Join(s, ", ") },
	}).Parse(pageHTML))
)

// The page's own output budget. Reports hold the tail of every attempt's
// output; hundreds of releases must still open quickly on a phone.
const (
	maxOutput = 8 << 10
	maxPage   = 6 << 20
)

type htmlRow struct {
	Version, Published, Runtime, Reason, Label string
	Verdict                                    model.Verdict
}

type htmlFilter struct {
	Verdict model.Verdict
	Label   string
	N       int
}

type htmlAttempt struct {
	Runtime string `json:"runtime"`
	Label   string `json:"label"`
	Stage   string `json:"stage"`
	Reason  string `json:"reason,omitempty"`
	End     string `json:"end"`
	Took    string `json:"took"`
	Output  string `json:"output,omitempty"`
	Cut     bool   `json:"cut,omitempty"`
}

type htmlRelease struct {
	Version   string        `json:"version"`
	Verdict   model.Verdict `json:"verdict"`
	Label     string        `json:"label"`
	Published string        `json:"published,omitempty"`
	Runtime   string        `json:"runtime,omitempty"`
	Reason    string        `json:"reason,omitempty"`
	Marks     []string      `json:"marks,omitempty"`
	Attempts  []htmlAttempt `json:"attempts,omitempty"`
}

func cellClass(c cell) string {
	if c.Inferred {
		return string(c.Verdict) + " inferred"
	}
	return string(c.Verdict)
}

// symbol is drawn inside a cell. All are in every font.
func symbol(v model.Verdict) string {
	switch v {
	case model.Affected:
		return "×"
	case model.Unaffected:
		return "·"
	case model.Absent:
		return "–"
	}
	return "?"
}

func htmlReleases(r *model.Report) []htmlRelease {
	n := 0
	for _, x := range r.Results {
		for _, a := range x.Attempts {
			n += min(len(a.Output), maxOutput)
		}
	}
	each := maxOutput
	if n > maxPage {
		each = max(maxOutput*(maxPage>>10)/(n>>10), 200)
	}
	out := make([]htmlRelease, len(r.Results))
	for i, x := range r.Results {
		h := htmlRelease{
			Version: clean(x.Version), Verdict: effective(x), Label: longLabel(x), Marks: marks(x),
			Published: dateOf(x.Published), Runtime: clean(x.Runtime), Reason: clean(x.Reason),
		}
		for _, a := range x.Attempts {
			text, short := tail(a.Output, each)
			h.Attempts = append(h.Attempts, htmlAttempt{
				Runtime: clean(a.Runtime), Label: verdictLabel(attemptVerdict(a)), Stage: clean(a.Stage),
				Reason: clean(a.Reason), End: ending(a), Took: duration(a.Duration), Output: cleanBlock(text), Cut: short,
			})
		}
		out[i] = h
	}
	return out
}

func cspHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return "'sha256-" + base64.StdEncoding.EncodeToString(h[:]) + "'"
}

// HTML writes one self-contained page that makes no external requests.
func HTML(w io.Writer, r *model.Report) error {
	v := newView(r)
	if len(v.Lines) > 20 {
		v.Lines = mergeLines(v.Lines)
	}
	releases := htmlReleases(r)
	var data bytes.Buffer
	// encoding/json escapes <, > and &, so the data cannot leave its element.
	if err := writeJSON(&data, releases); err != nil {
		return err
	}
	var rows []htmlRow
	for _, x := range releases {
		rows = append(rows, htmlRow{x.Version, x.Published, x.Runtime, x.Reason, x.Label, x.Verdict})
	}
	var filters []htmlFilter
	for _, k := range []model.Verdict{model.Affected, model.Unaffected, model.Absent, model.Unknown} {
		if n := v.Count[k]; n > 0 {
			filters = append(filters, htmlFilter{k, verdictLabel(k), n})
		}
	}
	var all []string
	for _, x := range v.Ranges {
		all = append(all, x.Text)
	}
	started := ""
	if !r.Started.IsZero() {
		started = r.Started.UTC().Format(time.RFC3339)
	}
	b := bufio.NewWriter(w)
	err := page.Execute(b, map[string]any{
		"V": v, "Rows": rows, "Filters": filters, "AllRanges": strings.Join(all, " || "),
		"Unknowns": v.Count[model.Unknown],
		"CSS":      template.CSS(pageCSS), "JS": template.JS(pageJS), "Data": template.JS(data.String()),
		"CSP": "default-src 'none'; img-src data:; base-uri 'none'; form-action 'none'; style-src " +
			cspHash(pageCSS) + "; script-src " + cspHash(pageJS),
		"Source": strings.TrimRight(cleanBlock(r.ReproSource), "\n"), "File": clean(r.Reproducer),
		"SHA": clean(r.ReproSHA256), "Rules": cleanAll(r.Rules), "How": how(r), "Started": started,
	})
	if err != nil {
		return err
	}
	return b.Flush()
}
