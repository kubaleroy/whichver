package ranges

import (
	"errors"
	"fmt"
	"strings"

	"github.com/kubaleroy/whichver/internal/version"
)

// Constraint is a parsed version filter. The zero value matches nothing.
type Constraint struct {
	sch  version.Scheme
	alts [][]term // any of these, each with all of its terms
}

type term struct{ op, v string }

// ParseConstraint parses a filter such as ">= 1.0, < 2.0 || 3.0.0". A comma
// means AND, "||" means OR, and a bare version means exactly that version.
// Versions may be shortened where the scheme is strict ("< 2" for npm).
// Comparison is plain version order: none of the special cases that npm or pip
// have for pre-releases apply.
func ParseConstraint(s string, sch version.Scheme) (Constraint, error) {
	if strings.TrimSpace(s) == "" {
		return Constraint{}, errors.New("empty version constraint")
	}
	c := Constraint{sch: sch}
	for _, alt := range strings.Split(s, "||") {
		var terms []term
		for _, part := range strings.Split(alt, ",") {
			t, err := parseTerm(part, sch)
			if err != nil {
				return Constraint{}, fmt.Errorf("version constraint %q: %w", s, err)
			}
			terms = append(terms, t)
		}
		c.alts = append(c.alts, terms)
	}
	return c, nil
}

func parseTerm(s string, sch version.Scheme) (term, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return term{}, errors.New("a part is empty")
	}
	op := "="
	for _, o := range []string{">=", "<=", "==", "!=", ">", "<", "="} {
		if rest, ok := strings.CutPrefix(s, o); ok {
			op, s = o, rest
			break
		}
	}
	if op == "==" {
		op = "="
	}
	v, ok := version.Coerce(s, sch)
	if !ok {
		return term{}, fmt.Errorf("%q is not a version; use >=, >, <=, <, = or != with a full version, joined by commas", strings.TrimSpace(s))
	}
	return term{op, v}, nil
}

// Match reports whether v satisfies the constraint. Invalid versions never do.
func (c Constraint) Match(v string) bool {
	if c.sch == nil || !c.sch.Valid(v) {
		return false
	}
	for _, alt := range c.alts {
		all := true
		for _, t := range alt {
			all = all && t.match(c.sch.Compare(v, t.v))
		}
		if all {
			return true
		}
	}
	return false
}

func (t term) match(cmp int) bool {
	switch t.op {
	case ">=":
		return cmp >= 0
	case ">":
		return cmp > 0
	case "<=":
		return cmp <= 0
	case "<":
		return cmp < 0
	case "!=":
		return cmp != 0
	}
	return cmp == 0
}
