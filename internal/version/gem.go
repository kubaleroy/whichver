package version

import (
	"regexp"
	"strings"
)

// Gem is the order used by RubyGems (Gem::Version, as of RubyGems 3.5).
func Gem() Scheme { return gem{} }

type gem struct{}

var (
	gemRe     = regexp.MustCompile(`^[0-9]+(?:\.[0-9a-zA-Z]+)*(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)
	gemSegRe  = regexp.MustCompile(`[0-9]+|[a-zA-Z]+`)
	gemTailRe = regexp.MustCompile(`([a-zA-Z.])[.0]+$`)
	gemMidRe  = regexp.MustCompile(`(^|\.)[0.]+([a-zA-Z])`)
)

// canonical returns the segments that count for ordering. As in RubyGems,
// zeros at the end and the first run of zeros before a word are dropped, so
// 1.0.a is 1.a and 1.0 is 1.
func (gem) canonical(v string) []string {
	v = strings.ReplaceAll(v, "-", ".pre.")
	v = gemTailRe.ReplaceAllString(v, "$1")
	if m := gemMidRe.FindStringSubmatchIndex(v); m != nil {
		v = v[:m[3]] + v[m[4]:]
	}
	return gemSegRe.FindAllString(v, -1)
}

func (gem) Valid(v string) bool { return len(v) <= maxLen && gemRe.MatchString(v) }

func (s gem) Compare(a, b string) int {
	if okA, okB := s.Valid(a), s.Valid(b); !okA || !okB {
		return cmpValidity(okA, okB)
	}
	x, y := s.canonical(a), s.canonical(b)
	for i := 0; i < len(x) || i < len(y); i++ {
		if c := cmpSegment(at(x, i), at(y, i), -1); c != 0 {
			return c
		}
	}
	return 0
}

func (s gem) Prerelease(v string) bool {
	return s.Valid(v) && strings.ContainsFunc(v, func(r rune) bool { return r > '9' || r == '-' })
}

func (s gem) Line(v string) string {
	if !s.Valid(v) {
		return ""
	}
	nums := gemSegRe.FindAllString(v, 2)
	if len(nums) == 2 && !isDigits(nums[1]) {
		nums = nums[:1]
	}
	return line(nums)
}
