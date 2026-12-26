package version

import (
	"regexp"
	"strings"
)

// PEP440 is the order used by PyPI. Every spelling that PEP 440 normalises is
// accepted ("1.0-Alpha.1" is "1.0a1"), except surrounding white space.
func PEP440() Scheme { return pep440{} }

type pep440 struct{}

// The groups are those of the reference pattern in PEP 440, appendix B.
var pep440Re = regexp.MustCompile(`^v?(?:([0-9]+)!)?` + // 1 epoch
	`([0-9]+(?:\.[0-9]+)*)` + // 2 release
	`(?:[-_.]?(alpha|a|beta|b|preview|pre|c|rc)[-_.]?([0-9]+)?)?` + // 3, 4 pre
	`(?:-([0-9]+)|[-_.]?(post|rev|r)[-_.]?([0-9]+)?)?` + // 5 or 6, 7 post
	`(?:[-_.]?(dev)[-_.]?([0-9]+)?)?` + // 8, 9 dev
	`(?:\+([a-z0-9]+(?:[-_.][a-z0-9]+)*))?$`) // 10 local

type pepParts struct {
	epoch   string
	release []string // without trailing zeros
	raw     []string // as written
	// phase orders the kinds of pre-release: 0 is a dev release of the final
	// version, 1 alpha, 2 beta, 3 rc, 4 none.
	phase         int
	pre           string
	hasPost       bool
	post          string
	hasDev        bool
	dev           string
	local         []string
	hasPreRelease bool
}

func (pep440) parse(v string) (p pepParts, ok bool) {
	if len(v) > maxLen {
		return p, false
	}
	m := pep440Re.FindStringSubmatch(asciiLower(v))
	if m == nil {
		return p, false
	}
	p.epoch = m[1]
	p.raw = strings.Split(m[2], ".")
	p.release = trimZeros(p.raw)
	p.pre = m[4]
	p.hasPost = m[5] != "" || m[6] != ""
	p.post = m[5] + m[7]
	p.hasDev = m[8] != ""
	p.dev = m[9]
	switch m[3] {
	case "a", "alpha":
		p.phase = 1
	case "b", "beta":
		p.phase = 2
	case "c", "rc", "pre", "preview":
		p.phase = 3
	default:
		p.phase = 4
		if p.hasDev && !p.hasPost {
			p.phase = 0
		}
	}
	p.hasPreRelease = m[3] != "" || p.hasDev
	if m[10] != "" {
		p.local = strings.FieldsFunc(m[10], func(r rune) bool { return r == '.' || r == '-' || r == '_' })
	}
	return p, true
}

func (s pep440) Valid(v string) bool {
	_, ok := s.parse(v)
	return ok
}

func (s pep440) Compare(a, b string) int {
	x, okA := s.parse(a)
	y, okB := s.parse(b)
	if !okA || !okB {
		return cmpValidity(okA, okB)
	}
	if c := cmpNum(x.epoch, y.epoch); c != 0 {
		return c
	}
	for i := 0; i < len(x.release) || i < len(y.release); i++ {
		if c := cmpNum(at(x.release, i), at(y.release, i)); c != 0 {
			return c
		}
	}
	if c := cmpInt(x.phase, y.phase); c != 0 {
		return c
	}
	if c := cmpNum(x.pre, y.pre); c != 0 {
		return c
	}
	if x.hasPost != y.hasPost {
		return cmpValidity(x.hasPost, y.hasPost)
	}
	if c := cmpNum(x.post, y.post); c != 0 {
		return c
	}
	if x.hasDev != y.hasDev { // a dev release comes before what it leads to
		return -cmpValidity(x.hasDev, y.hasDev)
	}
	if c := cmpNum(x.dev, y.dev); c != 0 {
		return c
	}
	for i := 0; i < len(x.local) && i < len(y.local); i++ {
		if c := cmpSegment(x.local[i], y.local[i], -1); c != 0 {
			return c
		}
	}
	return cmpInt(len(x.local), len(y.local))
}

func (s pep440) Prerelease(v string) bool {
	p, ok := s.parse(v)
	return ok && p.hasPreRelease
}

// Line includes the epoch when there is one: "1!2.0".
func (s pep440) Line(v string) string {
	p, ok := s.parse(v)
	if !ok {
		return ""
	}
	if e := strings.TrimLeft(p.epoch, "0"); e != "" {
		return e + "!" + line(p.raw)
	}
	return line(p.raw)
}

// asciiLower leaves other letters alone, so that Unicode case folding cannot
// make them look like ASCII.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c | 0x20
		}
	}
	return string(b)
}

// trimZeros drops trailing segments that are zero.
func trimZeros(s []string) []string {
	for len(s) > 0 && isDigits(s[len(s)-1]) && cmpNum(s[len(s)-1], "0") == 0 {
		s = s[:len(s)-1]
	}
	return s
}

func at(s []string, i int) string {
	if i < len(s) {
		return s[i]
	}
	return "0"
}
