package report

import (
	"strings"
	"testing"

	"github.com/kubaleroy/whichver/internal/model"
)

func TestFeatureInNoReleaseIsNoAnswer(t *testing.T) {
	r := &model.Report{Schema: 1, Ecosystem: "npm", Package: "x", Results: []model.Result{
		{Release: model.Release{Version: "1.0.0"}, Verdict: model.Absent},
		{Release: model.Release{Version: "1.1.0"}, Verdict: model.Absent},
	}}
	for name, f := range map[string]writer{"terminal": plain, "markdown": Markdown, "html": HTML} {
		if got := render(t, f, r); !strings.Contains(got, "No answer: the script found the feature in none") {
			t.Errorf("%s reads like an all-clear:\n%s", name, got)
		}
	}
	r.Results[1].Verdict = model.Unaffected
	if got := render(t, plain, r); !strings.Contains(got, "No release is affected") {
		t.Errorf("got:\n%s", got)
	}
}
