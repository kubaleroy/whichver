package engine

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/sandbox"
)

// Rule turns something observable about a run into a verdict.
type Rule struct {
	Verdict model.Verdict
	Text    string // the condition as written
	match   func(o sandbox.Outcome) bool
	timed   bool
}

// String gives the rule in the form the command line takes.
func (r Rule) String() string { return ruleNames[r.Verdict] + " " + r.Text }

var ruleNames = map[model.Verdict]string{
	model.Affected: "affected-if", model.Unaffected: "unaffected-if", model.Absent: "absent-if",
}

// ParseRule parses a condition such as "exit=1", "timeout" or "stdout~REGEX".
func ParseRule(v model.Verdict, cond string) (Rule, error) {
	cond = strings.TrimSpace(cond)
	r := Rule{Verdict: v, Text: cond}
	bad := func(why string) (Rule, error) {
		return Rule{}, fmt.Errorf("%s %q: %s", ruleNames[v], cond, why)
	}
	compact := strings.ReplaceAll(cond, " ", "")
	switch {
	case cond == "timeout":
		r.timed = true
		r.match = func(o sandbox.Outcome) bool { return o.TimedOut }
	case cond == "oom":
		r.match = func(o sandbox.Outcome) bool { return o.OOMKilled }
	case strings.HasPrefix(compact, "exit="), strings.HasPrefix(compact, "exit!="):
		eq := strings.HasPrefix(compact, "exit=")
		n, err := strconv.Atoi(strings.TrimLeft(compact, "exit!="))
		if err != nil || n < 0 || n > 255 {
			return bad("the exit code must be a number from 0 to 255")
		}
		r.match = func(o sandbox.Outcome) bool {
			return !o.TimedOut && !o.OOMKilled && !neverRanRE.Match(o.Stderr) && (o.ExitCode == n) == eq
		}
	default:
		stream, re, ok := strings.Cut(cond, "~")
		stream = strings.TrimSpace(stream)
		if !ok || (stream != "stdout" && stream != "stderr" && stream != "output") {
			return bad("use exit=N, exit!=N, timeout, oom, stdout~REGEX, stderr~REGEX or output~REGEX")
		}
		x, err := regexp.Compile("(?m)" + re)
		if err != nil {
			return bad(err.Error())
		}
		if x.MatchString("") {
			return bad("this pattern matches empty output, so it would always be true")
		}
		r.match = func(o sandbox.Outcome) bool {
			return stream != "stderr" && x.Match(o.Stdout) || stream != "stdout" && x.Match(o.Stderr)
		}
	}
	return r, nil
}

// neverRanRE matches what whichver's own run steps print, before exiting with 1,
// when they could not start the script. That exit code is not the script's.
var neverRanRE = regexp.MustCompile(`(?m)^error: (?:the script does not compile|TypeScript reproducers need Node\.js)\b`)

var markerRE = regexp.MustCompile(`(?m)^whichver: ?(affected|unaffected|absent)\b[ \t:]*([^\r\n]*)\r?$`)

// decision is what one run of the reproducer proved.
type decision struct {
	verdict model.Verdict
	reason  string
	timed   bool // rests on a timeout only, so it needs confirming
}

// decide weighs the lines the script printed together with the rules. Evidence
// for two different verdicts, or none at all, is Unknown.
func decide(o sandbox.Outcome, rules []Rule) decision {
	found := map[model.Verdict]string{}
	timed := true
	for _, m := range markerRE.FindAllSubmatch(o.Stdout, -1) {
		v := model.Verdict(m[1])
		if found[v] == "" {
			found[v] = strings.TrimSpace(string(m[2]))
			if found[v] == "" {
				found[v] = "the script printed " + string(v)
			}
		}
		timed = false
	}
	for _, r := range rules {
		if r.match(o) {
			if found[r.Verdict] == "" {
				found[r.Verdict] = "matched " + r.Text
			}
			timed = timed && r.timed
		}
	}
	switch len(found) {
	case 1:
		for v, why := range found {
			return decision{v, clip(why), timed}
		}
	case 0:
		return decision{verdict: model.Unknown, reason: noVerdict(o)}
	}
	return decision{verdict: model.Unknown, reason: "the run gave contradictory answers"}
}

func noVerdict(o sandbox.Outcome) string {
	switch {
	case o.TimedOut:
		return "the script ran out of time"
	case o.OOMKilled:
		return "the script ran out of memory"
	case o.ExitCode != 0:
		if l := errorLine(o.Stderr); l != "" {
			return "the script crashed: " + l
		}
		return fmt.Sprintf("the script crashed with exit code %d", o.ExitCode)
	}
	return "the script ended without giving a verdict"
}

var errorRE = regexp.MustCompile(`^(?:Uncaught )?(?:Error|[A-Za-z_][\w.]*(?:Error|Exception|Exit|Interrupt))\b.*|^(?:npm (?:error|ERR!)|error|ERROR|fatal|panic)[:! ].*`)

// noiseRE matches what Node.js and Rust print after the error itself.
var noiseRE = regexp.MustCompile("^(?:Node\\.js v\\d[\\w.-]*|[{}\\]]+|note: .*RUST_BACKTRACE.*)$")

// errorLine picks the line of a crash that tells a person most.
func errorLine(b []byte) string {
	var hit, last string
	for _, l := range bytes.Split(b, []byte("\n")) {
		s := strings.TrimSpace(string(l))
		if s == "" || noiseRE.MatchString(s) {
			continue
		}
		last = s
		if errorRE.MatchString(s) && !strings.Contains(s, "A complete log of this run") {
			hit = s
		}
	}
	if hit == "" {
		hit = last
	}
	return clip(hit)
}

func clip(s string) string {
	s = strings.ToValidUTF8(s, "?")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return s
}
