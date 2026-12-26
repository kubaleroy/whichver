package ranges

import (
	"encoding/json"
	"math/rand"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/version"
)

// results reads "1.0:a 1.1:u": a affected, s safe, n absent, u unknown,
// A inferred affected, S inferred safe, U skipped without inference.
func results(s string) []model.Result {
	var out []model.Result
	for _, f := range strings.Fields(s) {
		v, k, _ := strings.Cut(f, ":")
		r := model.Result{Release: model.Release{Version: v}}
		switch k {
		case "a":
			r.Verdict = model.Affected
		case "s":
			r.Verdict = model.Unaffected
		case "n":
			r.Verdict = model.Absent
		case "u":
			r.Verdict = model.Unknown
		case "A":
			r.Verdict, r.Inferred = model.Skipped, model.Affected
		case "S":
			r.Verdict, r.Inferred = model.Skipped, model.Unaffected
		case "U":
			r.Verdict = model.Skipped
		}
		out = append(out, r)
	}
	return out
}

func TestCompute(t *testing.T) {
	for _, c := range []struct{ in, text, unknown, osv string }{
		{"", "", "", `[]`},
		{"1:s 2:u 3:n", "", "", `[]`},
		{"1:u 2:u", "", "", `[]`},
		{"1:a 2:a 3:s", "< 3", "", `[{"introduced":"0"},{"fixed":"3"}]`},
		{"1:s 2:a 3:a 4:s", ">= 2, < 4", "", `[{"introduced":"2"},{"fixed":"4"}]`},
		{"1:n 2:a 3:a", ">= 2, <= 3", "", `[{"introduced":"2"},{"last_affected":"3"}]`},
		{"1:s 2:a", "= 2", "", `[{"introduced":"2"},{"last_affected":"2"}]`},
		{"1:a", "<= 1", "", `[{"introduced":"0"},{"last_affected":"1"}]`},
		{"1:u 2:a 3:s", "< 3", "1", `[{"introduced":"0"},{"fixed":"3"}]`},
		{"1:u 2:s 3:u 4:a 5:u 6:a 7:u 8:s 9:u", ">= 4, < 8", "3 5 7", `[{"introduced":"4"},{"fixed":"8"}]`},
		{"1:s 2:a 3:u", "= 2", "3", `[{"introduced":"2"},{"last_affected":"2"}]`},
		{"1:S 2:A 3:U 4:a 5:S", ">= 2, < 5", "3", `[{"introduced":"2"},{"fixed":"5"}]`},
		{"1.0:a 1.1:s 2.0:a 2.1:s", "< 1.1 || >= 2.0, < 2.1", "", `[{"introduced":"0"},{"fixed":"1.1"},{"introduced":"2.0"},{"fixed":"2.1"}]`},
		{"1.0:a 1.1:s 2.0:a 2.1:a", "< 1.1 || >= 2.0, <= 2.1", "", `[{"introduced":"0"},{"fixed":"1.1"},{"introduced":"2.0"}]`},
		{"1.0.0-rc.1:s 1.0.0-rc.2:a 1.0.0:a 1.0.1-beta:s", ">= 1.0.0-rc.2, < 1.0.1-beta", "", `[{"introduced":"1.0.0-rc.2"},{"fixed":"1.0.1-beta"}]`},
	} {
		ivs := Compute(results(c.in))
		var text, unknown []string
		for _, iv := range ivs {
			text = append(text, Text(iv))
			unknown = append(unknown, iv.Unknown...)
		}
		if got := strings.Join(text, " || "); got != c.text {
			t.Errorf("%s: text %q, want %q", c.in, got, c.text)
		}
		if got := strings.Join(unknown, " "); got != c.unknown {
			t.Errorf("%s: unknown %q, want %q", c.in, got, c.unknown)
		}
		if got, _ := json.Marshal(OSVEvents(ivs)); string(got) != c.osv {
			t.Errorf("%s: osv %s, want %s", c.in, got, c.osv)
		}
	}
}

// The text of random results must cover every affected release and no safe one,
// and may only leave out an unknown release that the interval lists.
func TestTextAgreesWithResults(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	kinds := []string{"a", "s", "n", "u", "A", "S", "U"}
	for range 3000 {
		var in []string
		for i := range r.Intn(12) {
			in = append(in, strconv.Itoa(i+1)+":"+kinds[r.Intn(len(kinds))])
		}
		res := results(strings.Join(in, " "))
		ivs := Compute(res)
		for _, x := range res {
			covered, listed := false, false
			for _, iv := range ivs {
				c, err := ParseConstraint(Text(iv), version.PEP440())
				if err != nil {
					t.Fatal(err)
				}
				covered = covered || c.Match(x.Version)
				listed = listed || slices.Contains(iv.Unknown, x.Version)
			}
			switch v := x.Effective(); {
			case v == model.Affected && !covered, v.Safe() && (covered || listed), v == model.Unknown && covered && !listed:
				t.Fatalf("%v: %s covered %v, listed %v", in, x.Version, covered, listed)
			}
		}
	}
}

func TestConstraint(t *testing.T) {
	all := []string{"0.9.0", "1.0.0-rc.1", "1.0.0", "1.5.0", "2.0.0", "3.0.0", "junk"}
	for _, c := range []struct {
		in   string
		want []string
	}{
		{">= 1.0.0, < 2.0.0", []string{"1.0.0", "1.5.0"}},
		{">=1.0.0,<2", []string{"1.0.0", "1.5.0"}},
		{"<1 || >2", []string{"0.9.0", "1.0.0-rc.1", "3.0.0"}},
		{"1.5.0", []string{"1.5.0"}}, {"= v1.5", []string{"1.5.0"}}, {"==1.5.0||0.9.0", []string{"0.9.0", "1.5.0"}},
		{"!= 1.0.0, <= 1.5.0", []string{"0.9.0", "1.0.0-rc.1", "1.5.0"}},
	} {
		k, err := ParseConstraint(c.in, version.SemVer())
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		var got []string
		for _, v := range all {
			if k.Match(v) {
				got = append(got, v)
			}
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q matches %v, want %v", c.in, got, c.want)
		}
	}
	for _, bad := range []string{"", " ", ",", ">=", ">= 1.0.0,", "|| 1.0.0", "^1.0.0", "~1.2", "1.x", ">= 1.0.0 < 2.0.0", "=> 1.0.0", "a|b", "1.0.0 | 2.0.0"} {
		if _, err := ParseConstraint(bad, version.SemVer()); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if (Constraint{}).Match("1.0.0") {
		t.Error("the zero Constraint matches")
	}
}

func FuzzParseConstraint(f *testing.F) {
	f.Add(">= 1.0.0, < 2 || = 3", "1.0.0")
	f.Fuzz(func(t *testing.T, s, v string) {
		for _, sch := range []version.Scheme{version.SemVer(), version.PEP440(), version.Gem(), version.Composer()} {
			if c, err := ParseConstraint(s, sch); err == nil {
				c.Match(v)
			}
		}
	})
}
