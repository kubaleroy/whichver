package advisory

import (
	"testing"

	"github.com/kubaleroy/whichver/internal/version"
)

func TestLastKnownAffected(t *testing.T) {
	for last, want := range map[string]map[string]bool{
		"<= 1.6.0": {"1.0.0": true, "1.6.0": true, "1.6.1": false},
		"< 1.6.0":  {"1.0.0": true, "1.6.0": false},
		"":         {"1.0.0": true, "9.0.0": true},
	} {
		a, err := Load([]byte(`{"id":"GHSA-aaaa-bbbb-cccc","affected":[{"package":{"ecosystem":"npm","name":"p"},
			"ranges":[{"type":"SEMVER","events":[{"introduced":"0"}]}],
			"database_specific":{"last_known_affected_version_range":"`+last+`"}}]}`), "npm", "p")
		if err != nil {
			t.Fatal(err)
		}
		for v, w := range want {
			if a.Covers(v, version.SemVer()) != w {
				t.Errorf("%q: Covers(%s) should be %v (%v)", last, v, w, a.Ranges())
			}
		}
	}
}
