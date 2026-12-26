package version

import "strings"

// SemVer is the order used by npm and crates.io: SemVer 2.0.0, strict, without
// a leading "v". Build metadata is accepted and ignored by Compare.
func SemVer() Scheme { return semver{} }

// GoMod is SemVer with the leading "v" of Go modules. The "v" is optional,
// because Go advisories write versions without it.
func GoMod() Scheme { return semver{optionalV: true} }

type semver struct{ optionalV bool }

type semverParts struct {
	core [3]string
	pre  []string
}

func (s semver) parse(v string) (p semverParts, ok bool) {
	if len(v) > maxLen {
		return p, false
	}
	if s.optionalV {
		v = strings.TrimPrefix(v, "v")
	}
	v, build, hasBuild := strings.Cut(v, "+")
	if hasBuild {
		for _, id := range strings.Split(build, ".") {
			if !isIdent(id) {
				return p, false
			}
		}
	}
	core, pre, hasPre := strings.Cut(v, "-")
	if hasPre {
		p.pre = strings.Split(pre, ".")
		for _, id := range p.pre {
			if !isIdent(id) || isDigits(id) && hasLeadingZero(id) {
				return p, false
			}
		}
	}
	nums := strings.Split(core, ".")
	if len(nums) != 3 {
		return p, false
	}
	for i, n := range nums {
		if !isDigits(n) || hasLeadingZero(n) {
			return p, false
		}
		p.core[i] = n
	}
	return p, true
}

func (s semver) Valid(v string) bool {
	_, ok := s.parse(v)
	return ok
}

func (s semver) Compare(a, b string) int {
	x, okA := s.parse(a)
	y, okB := s.parse(b)
	if !okA || !okB {
		return cmpValidity(okA, okB)
	}
	for i := range x.core {
		if c := cmpNum(x.core[i], y.core[i]); c != 0 {
			return c
		}
	}
	// A release sorts after all of its pre-releases.
	if len(x.pre) == 0 || len(y.pre) == 0 {
		return cmpInt(len(y.pre), len(x.pre))
	}
	for i := 0; i < len(x.pre) && i < len(y.pre); i++ {
		if c := cmpSegment(x.pre[i], y.pre[i], 1); c != 0 {
			return c
		}
	}
	return cmpInt(len(x.pre), len(y.pre))
}

func (s semver) Prerelease(v string) bool {
	p, ok := s.parse(v)
	return ok && len(p.pre) > 0
}

func (s semver) Line(v string) string {
	p, ok := s.parse(v)
	if !ok {
		return ""
	}
	return p.core[0] + "." + p.core[1]
}

func hasLeadingZero(s string) bool { return len(s) > 1 && s[0] == '0' }

func isIdent(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) && !isAlpha(s[i]) && s[i] != '-' {
			return false
		}
	}
	return s != ""
}
