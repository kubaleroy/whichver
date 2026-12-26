package version

import (
	"regexp"
	"strings"
)

// Composer is the order used by Packagist: composer/semver's normalisation
// followed by PHP's version_compare. Branches (dev-main, 1.x-dev) are invalid.
func Composer() Scheme { return composer{} }

type composer struct{}

const composerModifier = `[._-]?(?:(stable|beta|b|rc|alpha|a|patch|pl|p)((?:[.-]?[0-9]+)*)?)?([.-]?dev)?$`

var (
	composerRe     = regexp.MustCompile(`^v?([0-9]{1,5})(\.[0-9]+)?(\.[0-9]+)?(\.[0-9]+)?` + composerModifier)
	composerDateRe = regexp.MustCompile(`^v?([0-9]{4}(?:[.:-]?[0-9]{2}){1,6}(?:[.:-]?[0-9]{1,3}){0,2})` + composerModifier)
	composerMeta   = regexp.MustCompile(`^([^,\s+]+)\+[^\s]+$`)
)

// Ranks of one segment, in the order of PHP's version_compare. A version that
// has ended ranks between a release candidate and a further number.
const (
	rankDev = iota
	rankAlpha
	rankBeta
	rankRC
	rankEnd
	rankNumber
	rankPatch
)

type composerSeg struct {
	rank int
	num  string
}

// parse returns the numeric parts and the segments of the modifiers.
func (composer) parse(v string) (nums []string, mods []composerSeg, ok bool) {
	if len(v) > maxLen {
		return nil, nil, false
	}
	v = asciiLower(v)
	if m := composerMeta.FindStringSubmatch(v); m != nil {
		v = m[1]
	}
	var stability, number, dev string
	if m := composerRe.FindStringSubmatch(v); m != nil {
		nums = []string{m[1], "0", "0", "0"}
		for i := 1; i < 4; i++ {
			if m[i+1] != "" {
				nums[i] = m[i+1][1:]
			}
		}
		stability, number, dev = m[5], m[6], m[7]
	} else if m := composerDateRe.FindStringSubmatch(v); m != nil {
		nums = strings.FieldsFunc(m[1], func(r rune) bool { return r < '0' || r > '9' })
		stability, number, dev = m[2], m[3], m[4]
	} else {
		return nil, nil, false
	}
	rank := -1
	switch stability {
	case "":
	case "stable": // Composer stops here and ignores what follows
		return nums, nil, true
	case "a", "alpha":
		rank = rankAlpha
	case "b", "beta":
		rank = rankBeta
	case "rc":
		rank = rankRC
	case "p", "pl", "patch":
		rank = rankPatch
	}
	if rank >= 0 {
		mods = append(mods, composerSeg{rank: rank})
		for _, n := range strings.FieldsFunc(number, func(r rune) bool { return r == '.' || r == '-' }) {
			mods = append(mods, composerSeg{rankNumber, n})
		}
	}
	if dev != "" {
		mods = append(mods, composerSeg{rank: rankDev})
	}
	return nums, mods, true
}

func (s composer) Valid(v string) bool {
	_, _, ok := s.parse(v)
	return ok
}

func (s composer) Compare(a, b string) int {
	numA, modA, okA := s.parse(a)
	numB, modB, okB := s.parse(b)
	if !okA || !okB {
		return cmpValidity(okA, okB)
	}
	seg := func(nums []string, mods []composerSeg, i int) composerSeg {
		switch {
		case i < len(nums):
			return composerSeg{rankNumber, nums[i]}
		case i-len(nums) < len(mods):
			return mods[i-len(nums)]
		}
		return composerSeg{rank: rankEnd}
	}
	for i := 0; i < len(numA)+len(modA) || i < len(numB)+len(modB); i++ {
		x, y := seg(numA, modA, i), seg(numB, modB, i)
		if c := cmpInt(x.rank, y.rank); c != 0 {
			return c
		}
		if c := cmpNum(x.num, y.num); c != 0 {
			return c
		}
	}
	return 0
}

func (s composer) Prerelease(v string) bool {
	_, mods, ok := s.parse(v)
	if base, _, _ := strings.Cut(asciiLower(v), "+"); ok && strings.HasSuffix(base, "dev") {
		return true // also for "1.0-stable-dev", which sorts as 1.0
	}
	for _, m := range mods {
		if m.rank < rankEnd {
			return true
		}
	}
	return false
}

func (s composer) Line(v string) string {
	nums, _, ok := s.parse(v)
	if !ok {
		return ""
	}
	return line(nums)
}
