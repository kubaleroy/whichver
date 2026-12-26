package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/ranges"
)

// Schema is the report.json version this package reads and writes.
const Schema = 1

const maxJSON = 512 << 20

// JSON writes the report in the form ReadJSON reads back.
func JSON(w io.Writer, r *model.Report) error {
	c := *r
	if c.Schema == 0 {
		c.Schema = Schema
	}
	if c.Results == nil {
		c.Results = []model.Result{}
	}
	if c.Intervals == nil {
		c.Intervals = []model.Interval{}
	}
	return writeJSON(w, &c)
}

// writeJSON also escapes characters that are legal in JSON but could drive a
// terminal or hide text when the file is printed.
func writeJSON(w io.Writer, x any) error {
	b, err := json.MarshalIndent(x, "", "  ")
	if err != nil {
		return err
	}
	var out bytes.Buffer
	out.Grow(len(b) + 1)
	for i := 0; i < len(b); {
		if b[i] < 0x7f {
			out.WriteByte(b[i])
			i++
			continue
		}
		r, n := utf8.DecodeRune(b[i:])
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co) {
			if hi, lo := utf16.EncodeRune(r); hi != unicode.ReplacementChar {
				fmt.Fprintf(&out, `\u%04x\u%04x`, hi, lo)
			} else {
				fmt.Fprintf(&out, `\u%04x`, r)
			}
		} else {
			out.Write(b[i : i+n])
		}
		i += n
	}
	out.WriteByte('\n')
	_, err = w.Write(out.Bytes())
	return err
}

// ReadJSON reads a report written by JSON and checks its schema.
func ReadJSON(rd io.Reader) (*model.Report, error) {
	b, err := io.ReadAll(io.LimitReader(rd, maxJSON+1))
	if err != nil {
		return nil, fmt.Errorf("reading the report: %w", err)
	}
	if len(b) > maxJSON {
		return nil, errors.New("the report is larger than 512 MiB")
	}
	var head struct {
		Schema *int `json:"schema"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return nil, fmt.Errorf("this is not a whichver report: %w", err)
	}
	switch {
	case head.Schema == nil:
		return nil, errors.New("this is not a whichver report: it has no schema number")
	case *head.Schema > Schema:
		return nil, fmt.Errorf("this report has schema %d, but this whichver knows only schema %d; a newer whichver can read it", *head.Schema, Schema)
	case *head.Schema != Schema:
		return nil, fmt.Errorf("this report has schema %d, expected %d", *head.Schema, Schema)
	}
	r := new(model.Report)
	if err := json.Unmarshal(b, r); err != nil {
		return nil, fmt.Errorf("this is not a valid whichver report: %w", err)
	}
	for i, x := range r.Results {
		if x.Version == "" {
			return nil, fmt.Errorf("result %d of the report has no version", i+1)
		}
		ok := x.Inferred == ""
		switch x.Verdict {
		case model.Affected, model.Unaffected, model.Absent, model.Unknown:
		case model.Skipped:
			switch x.Inferred {
			case "", model.Affected, model.Unaffected, model.Absent, model.Unknown:
				ok = true
			}
		default:
			ok = false
		}
		if !ok {
			return nil, fmt.Errorf("the report has an invalid verdict %q (inferred %q) for release %q", x.Verdict, x.Inferred, x.Version)
		}
	}
	return r, nil
}

// outside returns the interval with versions spelled as advisory databases do:
// Go versions have no leading "v" there.
func outside(eco string, iv model.Interval) model.Interval {
	iv.Introduced = outsideVersion(eco, iv.Introduced)
	iv.LastAffected = outsideVersion(eco, iv.LastAffected)
	iv.Fixed = outsideVersion(eco, iv.Fixed)
	return iv
}

func outsideVersion(eco, v string) string {
	if ecoKey(eco) == "go" {
		v = strings.TrimPrefix(v, "v")
	}
	return v
}

type osvRange struct {
	Type   string            `json:"type"`
	Events []ranges.OSVEvent `json:"events"`
}

type osvAffected struct {
	Package struct {
		Ecosystem string `json:"ecosystem"`
		Name      string `json:"name"`
	} `json:"package"`
	Ranges   []osvRange     `json:"ranges"`
	Versions []string       `json:"versions"`
	Database map[string]any `json:"database_specific,omitempty"`
}

// OSV writes the "affected" part of an OSV 1.x record as JSON. Releases inside
// a range that could not be determined are named in database_specific.
func OSV(w io.Writer, r *model.Report) error {
	out := struct {
		Affected []osvAffected `json:"affected"`
	}{[]osvAffected{}}
	var a osvAffected
	a.Package.Name = r.Package
	a.Package.Ecosystem = r.Ecosystem
	kind := "ECOSYSTEM"
	if e, ok := ecoNames[ecoKey(r.Ecosystem)]; ok {
		a.Package.Ecosystem = e.osv
		if e.semver {
			kind = "SEMVER"
		}
	}
	// OSV does not allow "fixed" and "last_affected" in one range.
	var fixed, open []model.Interval
	var unknown []string
	for _, iv := range r.Intervals {
		for _, u := range iv.Unknown {
			unknown = append(unknown, outsideVersion(r.Ecosystem, u))
		}
		iv = outside(r.Ecosystem, iv)
		if iv.Fixed != "" {
			fixed = append(fixed, iv)
		} else {
			open = append(open, iv)
		}
	}
	for _, ivs := range [][]model.Interval{fixed, open} {
		if len(ivs) > 0 {
			a.Ranges = append(a.Ranges, osvRange{kind, ranges.OSVEvents(ivs)})
		}
	}
	for _, x := range r.Results {
		if effective(x) == model.Affected {
			a.Versions = append(a.Versions, outsideVersion(r.Ecosystem, x.Version))
		}
	}
	if len(unknown) > 0 {
		a.Database = map[string]any{"whichver_undetermined": unknown}
	}
	if len(a.Versions) > 0 {
		if a.Ranges == nil {
			a.Ranges = []osvRange{}
		}
		out.Affected = append(out.Affected, a)
	}
	return writeJSON(w, out)
}

// GHSA writes the values for GitHub's advisory form, one block per interval.
func GHSA(w io.Writer, r *model.Report) error {
	var b strings.Builder
	v := newView(r)
	if len(r.Intervals) == 0 {
		b.WriteString("There is nothing to enter in the form. " + v.Headline + "\n")
		_, err := io.WriteString(w, b.String())
		return err
	}
	eco := clean(r.Ecosystem)
	if e, ok := ecoNames[ecoKey(r.Ecosystem)]; ok {
		eco = e.ghsa
	}
	for i, iv := range r.Intervals {
		if i > 0 {
			b.WriteString("\n")
		}
		if len(r.Intervals) > 1 {
			fmt.Fprintf(&b, "Affected product %d of %d\n", i+1, len(r.Intervals))
		}
		iv = outside(r.Ecosystem, iv)
		patched := clean(ranges.Patched(iv))
		if patched == "" {
			patched = "None"
		}
		if iv.NewerUntested {
			patched = "Unknown"
		}
		fmt.Fprintf(&b, "Ecosystem:         %s\n", eco)
		fmt.Fprintf(&b, "Package name:      %s\n", clean(r.Package))
		fmt.Fprintf(&b, "Affected versions: %s\n", clean(ranges.Text(iv)))
		fmt.Fprintf(&b, "Patched versions:  %s\n", patched)
		for _, n := range v.Ranges[i].Notes {
			b.WriteString("Note, not for the form: " + n + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}
