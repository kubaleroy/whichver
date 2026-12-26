package version

import (
	"strings"
	"testing"
)

var schemes = map[string]Scheme{
	"semver": SemVer(), "gomod": GoMod(), "pep440": PEP440(), "gem": Gem(), "composer": Composer(),
}

var ugly = []string{
	"", "0", "v", "1", "1.0", "1.0.0", "v1.0.0", "01.0.0", "1.0.0.0", "1.0.0.0.0", "1.0.0-0", "1.0.0-00",
	"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11",
	"1.0.0-rc.1", "1.0.0-rc1", "1.0.0-RC1", "1.0.0--", "1.0.0-", "1.0.0+", "1.0.0+a", "1.0.0+b", "1.0.0-a+b",
	"v2.0.0+incompatible", "v0.0.0-20200101000000-abcdefabcdef", "1.0.a", "1.a", "1.a.0", "1.0.pre.1",
	"1.0.0.beta1", "1.0.0.beta.1", "1.0b1", "1.0-beta1", "1.0.0b1", "1!1.0", "0!1.0", "1.0.post1", "1.0-1",
	"1.0.dev1", "1.0a1.dev1", "1.0a1.post1.dev1", "1.0.post1.dev1", "1.0+local", "1.0+1", "1.0+local.1",
	"1.0.0-patch1", "1.0.0-p1", "1.0.0-p1-dev", "1.0.0-dev", "dev-main", "1.x-dev", "master", "1.0.0-stable",
	"2010.01.02", "20100102", "2010.01.02.5", "99999999999999999999.0.0", "99999999999999999998.0.0",
	"1.0.0\n", " 1.0.0", "1.0.0\x1b[31m", "1.0.0-\u017f", "\xff", "1..0", ".1", "1.", "-1.0.0", "--help",
}

func TestTotalOrder(t *testing.T) {
	for name, s := range schemes {
		t.Run(name, func(t *testing.T) {
			for _, a := range ugly {
				if s.Compare(a, a) != 0 {
					t.Errorf("%q is not equal to itself", a)
				}
				for _, b := range ugly {
					ab := s.Compare(a, b)
					if ab != -s.Compare(b, a) {
						t.Errorf("not antisymmetric: %q %q", a, b)
					}
					if s.Valid(a) && !s.Valid(b) && ab != 1 {
						t.Errorf("invalid %q does not sort before %q", b, a)
					}
					for _, c := range ugly {
						if ab <= 0 && s.Compare(b, c) <= 0 && s.Compare(a, c) > 0 {
							t.Errorf("not transitive: %q <= %q <= %q", a, b, c)
						}
						if ab == 0 && s.Compare(a, c) != s.Compare(b, c) {
							t.Errorf("%q equals %q, but they differ on %q", a, b, c)
						}
					}
				}
			}
		})
	}
}

func TestNothingOddIsValid(t *testing.T) {
	odd := []string{"", " 1.0.0", "1.0.0 ", "1.0.0\n", "1.0.0\x1b[31m", "--help", "-1.0.0", "../1.0.0", "1.0.0;id",
		"1.0.0/..", "\xff", "1.0.0-\u017f", "dev-main", "1." + strings.Repeat("0", 300)}
	for name, s := range schemes {
		for _, v := range odd {
			if s.Valid(v) {
				t.Errorf("%s accepts %q", name, v)
			}
		}
	}
	if SemVer().Valid("v1.0.0") {
		t.Error("SemVer accepts a leading v")
	}
}

func TestLine(t *testing.T) {
	for _, c := range []struct {
		s       Scheme
		v, want string
	}{
		{SemVer(), "4.17.21", "4.17"}, {SemVer(), "1.2.3-rc.1", "1.2"}, {SemVer(), "x", ""},
		{GoMod(), "v1.9.0", "1.9"},
		{PEP440(), "5", "5.0"}, {PEP440(), "2023.03", "2023.3"}, {PEP440(), "1!2.3.4", "1!2.3"}, {PEP440(), "2.0rc1", "2.0"},
		{Gem(), "7.0.0.beta1", "7.0"}, {Gem(), "1.beta", "1.0"},
		{Composer(), "v2.8.52", "2.8"}, {Composer(), "3", "3.0"},
	} {
		if got := c.s.Line(c.v); got != c.want {
			t.Errorf("Line(%q) = %q, want %q", c.v, got, c.want)
		}
	}
}

func TestCoerce(t *testing.T) {
	for _, c := range []struct {
		s       Scheme
		v, want string
	}{
		{SemVer(), " 4.17 ", "4.17.0"}, {SemVer(), "v4", "4.0.0"}, {SemVer(), "0", "0.0.0"}, {SemVer(), "4.x", ""},
		{SemVer(), "4.1-rc1", ""}, {SemVer(), "", ""}, {SemVer(), ".", ""}, {GoMod(), "v1.2", "1.2.0"},
		{PEP440(), "1.0", "1.0"}, {Gem(), "v1.0", "1.0"}, {Composer(), "v1", "v1"},
	} {
		if got, ok := Coerce(c.v, c.s); got != c.want || ok != (c.want != "") {
			t.Errorf("Coerce(%q) = %q, %v, want %q", c.v, got, ok, c.want)
		}
	}
}

func FuzzCompare(f *testing.F) {
	for i, v := range ugly {
		f.Add(v, ugly[(i*7+3)%len(ugly)], ugly[(i*11+5)%len(ugly)])
	}
	f.Fuzz(func(t *testing.T, a, b, c string) {
		for name, s := range schemes {
			ab, bc := s.Compare(a, b), s.Compare(b, c)
			if ab != -s.Compare(b, a) || s.Compare(a, a) != 0 {
				t.Errorf("%s: not antisymmetric: %q %q", name, a, b)
			}
			if ab <= 0 && bc <= 0 && s.Compare(a, c) > 0 {
				t.Errorf("%s: not transitive: %q %q %q", name, a, b, c)
			}
			s.Prerelease(a)
			if s.Valid(a) == (s.Line(a) == "") {
				t.Errorf("%s: Line(%q) = %q", name, a, s.Line(a))
			}
			if v, ok := Coerce(a, s); ok && !s.Valid(v) {
				t.Errorf("%s: Coerce(%q) gave invalid %q", name, a, v)
			}
		}
	})
}
