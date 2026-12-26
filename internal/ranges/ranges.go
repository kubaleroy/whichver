// Package ranges turns results into affected intervals and range text.
package ranges

import "github.com/kubaleroy/whichver/internal/model"

// Compute groups results, sorted oldest first, into runs of affected releases.
//
// Only a proven-safe release ends a run. An Unknown release never becomes
// affected and never ends a run; every Unknown release between the last
// proven-safe release before a run and the first one after it is listed in
// Interval.Unknown. Pre-releases take part like any other release.
func Compute(results []model.Result) []model.Interval {
	var (
		out      []model.Interval
		cur      *model.Interval
		pending  []string // unknown since the last proven release
		seenSafe bool
	)
	for _, r := range results {
		switch v := r.Effective(); {
		case v == model.Affected:
			if cur == nil {
				cur = &model.Interval{Introduced: r.Version, FromStart: !seenSafe}
			}
			cur.LastAffected = r.Version
			cur.Unknown = append(cur.Unknown, pending...)
			pending = nil
		case v.Safe():
			if cur != nil {
				cur.Fixed = r.Version
				cur.Unknown = append(cur.Unknown, pending...)
				out = append(out, *cur)
				cur = nil
			}
			pending = nil
			seenSafe = true
		default:
			pending = append(pending, r.Version)
		}
	}
	if cur != nil {
		cur.Unknown = append(cur.Unknown, pending...)
		out = append(out, *cur)
	}
	return out
}

// Text is the interval in the syntax of GitHub advisories.
//
// The upper bound is the first proven-safe release, not the last affected one,
// so Unknown releases between the two are covered: not warning somebody is
// worse than warning too many. Unknown releases before Introduced, and those
// after LastAffected when there is no fix, are not covered by the text. They
// are in Interval.Unknown and must be shown next to it.
func Text(iv model.Interval) string {
	upper := "<= " + iv.LastAffected
	if iv.Fixed != "" {
		upper = "< " + iv.Fixed
	}
	switch {
	case iv.FromStart:
		return upper
	case iv.Fixed == "" && iv.Introduced == iv.LastAffected:
		return "= " + iv.Introduced
	}
	return ">= " + iv.Introduced + ", " + upper
}

// Patched is the first patched version, or "" if there is none.
func Patched(iv model.Interval) string { return iv.Fixed }

// OSVEvent is one entry of affected[].ranges[].events; one field is set.
type OSVEvent struct {
	Introduced   string `json:"introduced,omitempty"`
	Fixed        string `json:"fixed,omitempty"`
	LastAffected string `json:"last_affected,omitempty"`
}

// OSVEvents is the events list of one OSV range that holds all intervals.
//
// The OSV schema forbids "fixed" and "last_affected" in one range. When some
// intervals have a fix and the last has none, that last one is left open, which
// covers later releases too. Call OSVEvents once per interval, giving one range
// each, to keep its last_affected.
func OSVEvents(ivs []model.Interval) []OSVEvent {
	anyFixed := false
	for _, iv := range ivs {
		anyFixed = anyFixed || iv.Fixed != ""
	}
	out := []OSVEvent{}
	for _, iv := range ivs {
		intro := iv.Introduced
		if iv.FromStart {
			intro = "0"
		}
		out = append(out, OSVEvent{Introduced: intro})
		if iv.Fixed != "" {
			out = append(out, OSVEvent{Fixed: iv.Fixed})
		} else if !anyFixed {
			out = append(out, OSVEvent{LastAffected: iv.LastAffected})
		}
	}
	return out
}
