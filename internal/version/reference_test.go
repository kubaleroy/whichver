package version

import (
	"bufio"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The files in testdata hold real registry versions and generated ugly ones,
// sorted by each ecosystem's own implementation: Python packaging, npm semver,
// golang.org/x/mod/semver, Gem::Version and composer/semver with PHP. A line
// holds versions that are equal, "p:" marks a pre-release and "!" an invalid
// version. WHICHVER_VERSION_REF may name a directory with larger files.
func TestAgainstReferences(t *testing.T) {
	dir := "testdata"
	if d := os.Getenv("WHICHVER_VERSION_REF"); d != "" {
		dir = d
	}
	for name, sch := range schemes {
		t.Run(name, func(t *testing.T) {
			f, err := os.Open(filepath.Join(dir, name+".txt"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			type entry struct {
				v    string
				rank int
			}
			var all []entry
			rank := 0
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				if bad, ok := strings.CutPrefix(sc.Text(), "! "); ok {
					if sch.Valid(bad) {
						t.Errorf("Valid(%q) = true", bad)
					}
					continue
				}
				rank++
				for _, tok := range strings.Fields(sc.Text()) {
					v := tok[2:]
					if !sch.Valid(v) {
						t.Errorf("Valid(%q) = false", v)
						continue
					}
					if got, want := sch.Prerelease(v), tok[0] == 'p'; got != want {
						t.Errorf("Prerelease(%q) = %v", v, got)
					}
					all = append(all, entry{v, rank})
				}
			}
			if err := sc.Err(); err != nil {
				t.Fatal(err)
			}
			if len(all) < 500 {
				t.Fatalf("only %d versions", len(all))
			}
			check := func(a, b entry) {
				if got, want := sch.Compare(a.v, b.v), cmpInt(a.rank, b.rank); got != want {
					t.Errorf("Compare(%q, %q) = %d, want %d", a.v, b.v, got, want)
				}
			}
			for i := 1; i < len(all); i++ {
				check(all[i-1], all[i])
				check(all[i], all[i-1])
			}
			r := rand.New(rand.NewSource(1))
			for range 50000 {
				check(all[r.Intn(len(all))], all[r.Intn(len(all))])
			}
		})
	}
}
