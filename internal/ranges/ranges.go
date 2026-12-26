// Package ranges turns results into affected intervals and range text.
package ranges

import (
	"errors"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

// Compute groups results, sorted oldest first, into affected intervals.
func Compute(results []model.Result) []model.Interval { return nil }

// Text is the interval in GitHub advisory syntax.
func Text(iv model.Interval) string { return "" }

// Patched is the first patched version, or "".
func Patched(iv model.Interval) string { return iv.Fixed }

// OSVEvent is one entry of affected[].ranges[].events; one field is set.
type OSVEvent struct {
	Introduced   string `json:"introduced,omitempty"`
	Fixed        string `json:"fixed,omitempty"`
	LastAffected string `json:"last_affected,omitempty"`
}

// OSVEvents is the events list for all intervals, in order.
func OSVEvents(ivs []model.Interval) []OSVEvent { return nil }

// Constraint is a parsed version filter.
type Constraint struct{}

// ParseConstraint parses a filter such as ">= 1.0, < 2.0 || 3.0.0".
func ParseConstraint(s string, sch version.Scheme) (Constraint, error) {
	return Constraint{}, errors.New("not implemented")
}

// Match reports whether v satisfies the constraint.
func (c Constraint) Match(v string) bool { return false }
