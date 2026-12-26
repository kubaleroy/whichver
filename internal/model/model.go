// Package model holds the types shared by every other package. It has no
// behaviour beyond small helpers, so that any package may import it.
package model

import "time"

// Verdict is the answer for one release.
type Verdict string

const (
	// Affected means the reproducer showed the problem.
	Affected Verdict = "affected"
	// Unaffected means the reproducer ran to its end and the problem was not there.
	Unaffected Verdict = "unaffected"
	// Absent means the vulnerable feature does not exist in this release. It
	// counts as not affected, but is reported apart from Unaffected.
	Absent Verdict = "absent"
	// Unknown means the run proved nothing: install failure, crash, timeout
	// without a rule for it, contradictory output. It is never guessed away.
	Unknown Verdict = "unknown"
	// Skipped means the release was not executed (fast mode). Inferred holds
	// the verdict its neighbours imply.
	Skipped Verdict = "skipped"
)

// Safe reports whether v is a proven "not affected".
func (v Verdict) Safe() bool { return v == Unaffected || v == Absent }

// Release is one published version of a package, as its registry lists it.
type Release struct {
	Version    string    `json:"version"`
	Published  time.Time `json:"published,omitzero"`
	Prerelease bool      `json:"prerelease,omitempty"`
	// Yanked covers yanked, retracted and deprecated-as-broken releases that
	// can still be installed. Unpublished releases are not listed at all.
	Yanked bool `json:"yanked,omitempty"`
	// Meta is private to the ecosystem that produced the release
	// (for example requires_python, or the sdist URL and hash).
	Meta map[string]string `json:"-"`
}

// Attempt is one execution of a release in one runtime.
type Attempt struct {
	Runtime string  `json:"runtime"` // runtime ID, e.g. "node22"
	Verdict Verdict `json:"verdict"`
	// Stage is where the attempt ended: "install", "build" or "run".
	Stage    string        `json:"stage"`
	Reason   string        `json:"reason,omitempty"` // one line, for people
	ExitCode int           `json:"exit_code"`
	TimedOut bool          `json:"timed_out,omitempty"`
	Duration time.Duration `json:"duration_ns"`
	// Output is the tail of the combined stdout and stderr. It is untrusted.
	Output string `json:"output,omitempty"`
}

// Result is the final word on one release.
type Result struct {
	Release
	Verdict Verdict `json:"verdict"`
	// Inferred is set only when Verdict is Skipped.
	Inferred Verdict   `json:"inferred,omitempty"`
	Runtime  string    `json:"runtime,omitempty"` // runtime of the deciding attempt
	Reason   string    `json:"reason,omitempty"`
	Attempts []Attempt `json:"attempts,omitempty"`
	Cached   bool      `json:"cached,omitempty"`
}

// Effective is the verdict to use for ranges: the inferred one for skipped
// releases, otherwise the verdict itself.
func (r Result) Effective() Verdict {
	if r.Verdict == Skipped {
		if r.Inferred == "" {
			return Unknown
		}
		return r.Inferred
	}
	return r.Verdict
}

// Interval is one contiguous run of affected releases, in version order.
type Interval struct {
	// Introduced is the first affected release. FromStart is true when it is
	// also the first release tested, so earlier history is not proven.
	Introduced string `json:"introduced"`
	FromStart  bool   `json:"from_start,omitempty"`
	// LastAffected is the last affected release of the run.
	LastAffected string `json:"last_affected"`
	// Fixed is the first proven-safe release after the run, or "" if none.
	Fixed string `json:"fixed,omitempty"`
	// Unknown lists releases inside the run, or between the run and its proven
	// edges, whose verdict is Unknown.
	Unknown []string `json:"unknown,omitempty"`
	// OlderUntested and NewerUntested mean that the run left out (--versions)
	// the releases just before or after, so the edge there is not proven.
	OlderUntested bool `json:"older_untested,omitempty"`
	NewerUntested bool `json:"newer_untested,omitempty"`
}

// Comparison is a published advisory checked against the results.
type Comparison struct {
	ID      string   `json:"id"`
	Aliases []string `json:"aliases,omitempty"`
	Summary string   `json:"summary,omitempty"`
	URL     string   `json:"url,omitempty"`
	// Ranges is the advisory's own claim, printable, e.g. ">= 1.0.0, < 1.2.3".
	Ranges []string `json:"ranges"`
	// Missed: proven affected, but the advisory does not list them. Dangerous.
	Missed []string `json:"missed,omitempty"`
	// Overclaimed: the advisory lists them, but they are proven safe.
	Overclaimed []string `json:"overclaimed,omitempty"`
	// Unverified: could not be tested, so neither confirmed nor refuted.
	Unverified []string `json:"unverified,omitempty"`
	Agreed     int      `json:"agreed"`
}

// Report is everything one run produced. It is what report.json holds.
type Report struct {
	Schema      int           `json:"schema"` // 1
	Tool        string        `json:"tool"`   // "whichver 0.1.0"
	Ecosystem   string        `json:"ecosystem"`
	Package     string        `json:"package"`
	Started     time.Time     `json:"started"`
	Elapsed     time.Duration `json:"elapsed_ns"`
	Reproducer  string        `json:"reproducer"` // file name
	ReproSHA256 string        `json:"reproducer_sha256"`
	ReproSource string        `json:"reproducer_source,omitempty"`
	Rules       []string      `json:"rules,omitempty"`
	Mode        string        `json:"mode"` // "all" or "fast"
	Deps        string        `json:"deps"` // "release-date" or "latest"
	// Results are sorted by version, oldest first, using the ecosystem's order.
	Results    []Result    `json:"results"`
	Intervals  []Interval  `json:"intervals"`
	Comparison *Comparison `json:"comparison,omitempty"`
}

// Counts returns the number of results per effective verdict.
func (r *Report) Counts() map[Verdict]int {
	m := map[Verdict]int{}
	for _, x := range r.Results {
		m[x.Effective()]++
	}
	return m
}
