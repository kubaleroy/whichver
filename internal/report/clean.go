package report

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ansi matches terminal escape sequences: CSI, string sequences (OSC, DCS, ...)
// and two-byte escapes, in their 7-bit and 8-bit forms. An unterminated string
// sequence loses only its introducer, so that it cannot swallow real output.
var ansi = regexp.MustCompile("(?:\x1b\\[|\u009b)[0-?]*[ -/]*[@-~]?" +
	"|(?:\x1b[\\]PX^_]|[\u0090\u0098\u009d-\u009f])[^\x07\x1b\u009c\n]*(?:\x07|\x1b\\\\|\u009c)" +
	"|\x1b[ -/]*[0-~]?")

// cleanBlock makes hostile multi-line text inert: no escape sequences, control
// characters, invisible or direction-changing characters.
func cleanBlock(s string) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = ansi.ReplaceAllString(s, "")
	var b strings.Builder
	b.Grow(len(s))
	marks := 0
	for _, r := range s {
		if unicode.Is(unicode.M, r) {
			if marks++; marks > 3 {
				continue
			}
		} else {
			marks = 0
		}
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == '\r' || r == 0x2028 || r == 0x2029:
			b.WriteByte('\n')
		case unicode.Is(unicode.Cc, r), r >= 0x200b && r <= 0x200d, r == 0x2060, r == 0xfeff:
			// dropped
		case unicode.In(r, unicode.Cf, unicode.Co, unicode.Cs):
			b.WriteRune('\uFFFD')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// clean makes hostile text inert and puts it on one line of at most 300 runes.
func clean(s string) string { return cleanTo(s, 300) }

func cleanTo(s string, max int) string {
	if len(s) > max*16 {
		s = s[:max*16]
	}
	return cut(strings.Join(strings.Fields(cleanBlock(s)), " "), max)
}

// cut shortens s to max runes, marking the cut.
func cut(s string, max int) string {
	if max < 1 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max-1]) + "…"
}

// tail keeps the last max bytes of s, on a rune boundary.
func tail(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	i := len(s) - max
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:], true
}

func cleanAll(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = clean(s)
	}
	return out
}
