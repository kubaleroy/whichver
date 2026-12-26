package version

import "strings"

// maxLen bounds every version string. npm uses the same limit; nothing real
// comes near it.
const maxLen = 256

// Coerce turns a version as people and advisories write it into one that sch
// accepts: it trims space, and where the scheme is strict it drops a leading
// "v" and fills missing parts ("4.17" becomes "4.17.0" for npm). It reports
// false when nothing sensible can be made of s.
func Coerce(s string, sch Scheme) (string, bool) {
	s = strings.TrimSpace(s)
	if sch.Valid(s) {
		return s, true
	}
	if len(s) > 1 && s[0] == 'v' && isDigit(s[1]) {
		s = s[1:]
		if sch.Valid(s) {
			return s, true
		}
	}
	for _, r := range s {
		if r != '.' && (r < '0' || r > '9') {
			return "", false
		}
	}
	for _, pad := range []string{".0", ".0.0"} {
		if sch.Valid(s + pad) {
			return s + pad, true
		}
	}
	return "", false
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }
func isAlpha(c byte) bool { return 'a' <= c|0x20 && c|0x20 <= 'z' }

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) {
			return false
		}
	}
	return s != ""
}

// cmpNum compares two digit strings by value, whatever their size.
func cmpNum(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return cmpInt(len(a), len(b))
	}
	return strings.Compare(a, b)
}

// cmpSegment compares two segments: numbers by value, words by their bytes.
// wordVsNum is the result when a is a word and b is a number.
func cmpSegment(a, b string, wordVsNum int) int {
	numA, numB := isDigits(a), isDigits(b)
	switch {
	case numA && numB:
		return cmpNum(a, b)
	case numA:
		return -wordVsNum
	case numB:
		return wordVsNum
	}
	return strings.Compare(a, b)
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// cmpValidity orders a pair of which at least one is invalid: invalid first.
func cmpValidity(okA, okB bool) int {
	switch {
	case okA:
		return 1
	case okB:
		return -1
	}
	return 0
}

// line builds "major.minor" from numeric parts, without leading zeros, so that
// 2023.01 and 2023.1 are one line.
func line(parts []string) string {
	out := [2]string{"0", "0"}
	for i := 0; i < len(parts) && i < 2; i++ {
		if n := strings.TrimLeft(parts[i], "0"); n != "" {
			out[i] = n
		}
	}
	return out[0] + "." + out[1]
}
