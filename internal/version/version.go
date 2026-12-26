// Package version orders version strings the way each ecosystem does.
package version

// Scheme is one ecosystem's idea of what a version is and how two compare.
// Implementations must never panic on hostile input: registry data is untrusted.
type Scheme interface {
	// Valid reports whether v parses. Invalid versions are dropped from runs.
	Valid(v string) bool
	// Compare returns -1, 0 or 1. Both must be Valid; if one is not, it sorts first.
	Compare(a, b string) int
	// Prerelease reports whether v is a pre-release (alpha, rc, dev, ...).
	Prerelease(v string) bool
	// Line names the release line v belongs to, "major.minor" (for example
	// "4.17"). Fast mode looks for one change per line, and reports group by it.
	Line(v string) string
}
