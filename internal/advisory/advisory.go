// Package advisory reads OSV records and checks them against results.
package advisory

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

// maxRecord bounds the size of one OSV record.
const maxRecord = 16 << 20

// Advisory is one OSV record, reduced to one package. Its strings hold no
// control characters, but are otherwise untrusted text.
type Advisory struct {
	ID        string
	Aliases   []string
	Summary   string
	Details   string
	URL       string
	Withdrawn string // RFC 3339 time, or ""
	Affected  []Range
	Versions  []string // versions the record lists one by one
}

// Range is one OSV range of type SEMVER or ECOSYSTEM.
type Range struct {
	Type   string  `json:"type"`
	Events []Event `json:"events"`
}

// Event is one OSV range event; one field is set.
type Event struct {
	Introduced   string `json:"introduced,omitempty"`
	Fixed        string `json:"fixed,omitempty"`
	LastAffected string `json:"last_affected,omitempty"`
	Limit        string `json:"limit,omitempty"`
}

type record struct {
	ID        string   `json:"id"`
	Aliases   []string `json:"aliases"`
	Summary   string   `json:"summary"`
	Details   string   `json:"details"`
	Withdrawn string   `json:"withdrawn"`
	Affected  []struct {
		Package struct {
			Name      string `json:"name"`
			Ecosystem string `json:"ecosystem"`
		} `json:"package"`
		Ranges   []Range  `json:"ranges"`
		Versions []string `json:"versions"`
		Database struct {
			// GitHub's upper bound for ranges that have no fix. OSV events
			// can not say it, so the range alone would read as open-ended.
			LastKnown string `json:"last_known_affected_version_range"`
		} `json:"database_specific"`
	} `json:"affected"`
}

// errNotListed means that a record is fine but says nothing about the package.
var errNotListed = errors.New("package not listed")

// Load parses an OSV JSON record and keeps what it says about pkg.
func Load(data []byte, osvEcosystem, pkg string) (*Advisory, error) {
	rec, err := parse(data)
	if err != nil {
		return nil, err
	}
	return rec.reduce(osvEcosystem, pkg)
}

// LoadFile is Load for a file.
func LoadFile(path, osvEcosystem, pkg string) (*Advisory, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := readRecord(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	a, err := Load(data, osvEcosystem, pkg)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return a, nil
}

func readRecord(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxRecord+1))
	if err == nil && len(data) > maxRecord {
		err = errors.New("the OSV record is too large")
	}
	return data, err
}

func parse(data []byte) (*record, error) {
	var rec record
	if err := json.Unmarshal(data, &rec); err != nil {
		return nil, fmt.Errorf("not an OSV record: %s", clean(err.Error(), false))
	}
	if rec.ID == "" {
		return nil, errors.New("not an OSV record: it has no id")
	}
	return &rec, nil
}

func (rec *record) reduce(ecosystem, pkg string) (*Advisory, error) {
	a := &Advisory{
		ID:        clean(rec.ID, false),
		Summary:   clean(rec.Summary, false),
		Details:   clean(rec.Details, true),
		Withdrawn: clean(rec.Withdrawn, false),
	}
	if id, err := checkID(a.ID); err == nil {
		a.URL = "https://osv.dev/vulnerability/" + id
		if strings.HasPrefix(id, "GHSA-") {
			a.URL = "https://github.com/advisories/" + id
		}
	}
	for _, s := range rec.Aliases {
		a.Aliases = append(a.Aliases, clean(s, false))
	}
	found := false
	var others []string
	for _, aff := range rec.Affected {
		// "Packagist:https://..." names another registry of the same kind.
		eco, _, _ := strings.Cut(aff.Package.Ecosystem, ":")
		if !strings.EqualFold(eco, ecosystem) || normName(ecosystem, aff.Package.Name) != normName(ecosystem, pkg) {
			name := clean(eco+":"+aff.Package.Name, false)
			if name != ":" && len(others) < 5 && !slices.Contains(others, name) {
				others = append(others, name)
			}
			continue
		}
		found = true
		for _, r := range aff.Ranges {
			if r.Type != "SEMVER" && r.Type != "ECOSYSTEM" {
				continue
			}
			for i, e := range r.Events {
				r.Events[i] = Event{clean(e.Introduced, false), clean(e.Fixed, false), clean(e.LastAffected, false), clean(e.Limit, false)}
			}
			if n := len(r.Events); n > 0 && r.Events[n-1].Introduced != "" {
				last := strings.TrimSpace(clean(aff.Database.LastKnown, false))
				if v, ok := strings.CutPrefix(last, "<="); ok {
					r.Events = append(r.Events, Event{LastAffected: strings.TrimSpace(v)})
				} else if v, ok := strings.CutPrefix(last, "<"); ok {
					r.Events = append(r.Events, Event{Fixed: strings.TrimSpace(v)})
				}
			}
			a.Affected = append(a.Affected, r)
		}
		for _, v := range aff.Versions {
			a.Versions = append(a.Versions, clean(v, false))
		}
	}
	if !found {
		msg := "it names no packages"
		if len(others) > 0 {
			msg = "it covers " + strings.Join(others, ", ")
		}
		return nil, fmt.Errorf("%s does not cover %s:%s (%s): %w", a.ID, ecosystem, pkg, msg, errNotListed)
	}
	return a, nil
}

var pypiSeparators = regexp.MustCompile(`[-_.]+`)

// normName maps the spellings that a registry treats as one name to one.
func normName(ecosystem, name string) string {
	switch strings.ToLower(ecosystem) {
	case "pypi":
		return pypiSeparators.ReplaceAllString(strings.ToLower(name), "-")
	case "crates.io":
		return strings.ReplaceAll(strings.ToLower(name), "_", "-")
	case "packagist":
		return strings.ToLower(name)
	}
	return name
}

// clean removes control and format characters (terminal escapes, bidirectional
// overrides). Only multi-line text keeps newlines and tabs.
func clean(s string, multiline bool) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			if multiline {
				return r
			}
			return ' '
		case unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp):
			return -1
		}
		return r
	}, s)
}

// Covers reports whether the advisory says that v is affected, by the
// evaluation algorithm of the OSV schema: v is listed, or lies in a range.
// A range with a bound that is not a version in sch says nothing.
func (a *Advisory) Covers(v string, sch version.Scheme) bool {
	if slices.Contains(a.Versions, v) {
		return true
	}
	if !sch.Valid(v) {
		return false
	}
	for _, s := range a.Versions {
		if sch.Valid(s) && sch.Compare(s, v) == 0 {
			return true
		}
	}
	for _, r := range a.Affected {
		if r.covers(v, sch) {
			return true
		}
	}
	return false
}

// readable reports whether the record's claim can be evaluated: it lists
// versions or ranges, and all bounds are versions in sch. A record that only
// names commits, for example, neither covers a release nor misses it.
func (a *Advisory) readable(sch version.Scheme) bool {
	for _, r := range a.Affected {
		for _, e := range r.Events {
			for _, v := range []string{e.Introduced, e.Fixed, e.LastAffected, e.Limit} {
				if _, ok := version.Coerce(v, sch); !ok && v != "" && v != "0" && v != "*" {
					return false
				}
			}
		}
	}
	return len(a.Affected)+len(a.Versions) > 0
}

func (r Range) covers(v string, sch version.Scheme) bool {
	type bound struct {
		kind byte   // 'i'ntroduced, 'f'ixed, 'l'ast affected
		v    string // "" is before everything
	}
	var bounds []bound
	limited, belowLimit := false, false
	for _, e := range r.Events {
		b := bound{'i', e.Introduced}
		switch {
		case e.Introduced != "":
		case e.Fixed != "":
			b = bound{'f', e.Fixed}
		case e.LastAffected != "":
			b = bound{'l', e.LastAffected}
		case e.Limit != "":
			limited = true
			c, ok := version.Coerce(e.Limit, sch)
			belowLimit = belowLimit || e.Limit == "*" || ok && sch.Compare(v, c) < 0
			continue
		default:
			continue
		}
		if b.kind == 'i' && b.v == "0" {
			b.v = ""
		} else {
			c, ok := version.Coerce(b.v, sch)
			if !ok {
				return false
			}
			b.v = c
		}
		bounds = append(bounds, b)
	}
	if limited && !belowLimit {
		return false
	}
	// Compare puts the invalid "" first. The sort is stable, so that events on
	// the same version keep the order they are listed in.
	slices.SortStableFunc(bounds, func(x, y bound) int { return sch.Compare(x.v, y.v) })
	in := false
	for _, b := range bounds {
		c := sch.Compare(v, b.v)
		switch {
		case b.kind == 'i' && c >= 0:
			in = true
		case b.kind == 'f' && c >= 0, b.kind == 'l' && c > 0:
			in = false
		}
	}
	return in
}

// Ranges is the advisory's claim in the syntax of GitHub advisories. A record
// that has no ranges gives its listed versions instead.
func (a *Advisory) Ranges() []string {
	out := []string{}
	add := func(s string) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, r := range a.Affected {
		lower, open, limit := "", false, ""
		for _, e := range r.Events {
			if e.Limit != "" && e.Limit != "*" {
				limit = " (limit " + e.Limit + ")"
			}
		}
		end := func(upper string) {
			switch {
			case upper == "":
				add(">= " + lower + limit)
			case lower == "0" || !open:
				add(upper + limit)
			case upper == "<= "+lower:
				add("= " + lower + limit)
			default:
				add(">= " + lower + ", " + upper + limit)
			}
			open = false
		}
		for _, e := range r.Events {
			switch {
			case e.Introduced != "":
				if open {
					end("")
				}
				lower, open = e.Introduced, true
			case e.Fixed != "":
				end("< " + e.Fixed)
			case e.LastAffected != "":
				end("<= " + e.LastAffected)
			}
		}
		if open {
			end("")
		}
	}
	if len(out) == 0 {
		for _, v := range a.Versions {
			add("= " + v)
		}
	}
	return out
}

// Compare checks the advisory against the results. Only executed or inferred
// verdicts count for or against it; Unknown releases go to Unverified, and so
// do releases about which the advisory's claim can not be read.
func Compare(a *Advisory, results []model.Result, sch version.Scheme) *model.Comparison {
	c := &model.Comparison{ID: a.ID, Aliases: a.Aliases, Summary: a.Summary, URL: a.URL, Ranges: a.Ranges()}
	readable := a.readable(sch)
	for _, r := range results {
		v := r.Effective()
		if v != model.Affected && !v.Safe() || !readable && !a.Covers(r.Version, sch) {
			c.Unverified = append(c.Unverified, r.Version)
			continue
		}
		switch covered := a.Covers(r.Version, sch); {
		case covered == (v == model.Affected):
			c.Agreed++
		case covered:
			c.Overclaimed = append(c.Overclaimed, r.Version)
		default:
			c.Missed = append(c.Missed, r.Version)
		}
	}
	return c
}
