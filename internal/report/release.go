package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/kubaleroy/whichver/internal/model"
)

// Release writes one release with all its attempts as plain text.
func Release(w io.Writer, r model.Result) error {
	var b strings.Builder
	why := func(s string) string {
		if s = clean(s); s != "" {
			return ": " + s
		}
		return ""
	}
	fmt.Fprintf(&b, "%s is %s%s\n", clean(r.Version), longLabel(r), why(r.Reason))
	if d := dateOf(r.Published); d != "" {
		fmt.Fprintf(&b, "Published %s\n", d)
	}
	for _, m := range marks(r) {
		b.WriteString(strings.ToUpper(m[:1]) + m[1:] + "\n")
	}
	if len(r.Attempts) == 0 {
		b.WriteString("\nThis release was not run.\n")
	}
	for i, a := range r.Attempts {
		fmt.Fprintf(&b, "\nAttempt %d of %d in %s: %s%s\n", i+1, len(r.Attempts), clean(a.Runtime), verdictLabel(attemptVerdict(a)), why(a.Reason))
		fmt.Fprintf(&b, "Ended at the %s step after %s, %s.\n", clean(a.Stage), duration(a.Duration), ending(a))
		out := strings.Trim(cleanBlock(a.Output), "\n")
		if strings.TrimSpace(out) == "" {
			b.WriteString("It printed nothing.\n")
			continue
		}
		b.WriteString("Output:\n")
		for _, l := range strings.Split(out, "\n") {
			b.WriteString("  | " + l + "\n")
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func attemptVerdict(a model.Attempt) model.Verdict {
	if a.Verdict == model.Affected || a.Verdict.Safe() {
		return a.Verdict
	}
	return model.Unknown
}

func ending(a model.Attempt) string {
	if a.TimedOut {
		return "stopped at the time limit"
	}
	return fmt.Sprintf("exit code %d", a.ExitCode)
}

// longLabel is the verdict of a release, with how it was reached.
func longLabel(r model.Result) string {
	v := effective(r)
	s := verdictLabel(v)
	if v == model.Absent {
		s = "not affected, the feature does not exist in it"
	}
	if r.Verdict == model.Skipped {
		if v == model.Unknown {
			return "unknown, not run"
		}
		s += ", judged by the releases around it"
	}
	return s
}

func marks(r model.Result) []string {
	var m []string
	if r.Prerelease {
		m = append(m, "pre-release")
	}
	if r.Yanked {
		m = append(m, "withdrawn by its publisher")
	}
	if r.Cached {
		m = append(m, "result kept from an earlier run")
	}
	return m
}
