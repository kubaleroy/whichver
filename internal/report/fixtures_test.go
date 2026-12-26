package report

import (
	"fmt"
	"strings"
	"time"

	"github.com/kubaleroy/whichver/internal/model"
	"github.com/kubaleroy/whichver/internal/ranges"
)

var day0 = time.Date(2019, 3, 4, 10, 0, 0, 0, time.UTC)

// rel makes a result; code is a map letter, as in the terminal report.
func rel(i int, version string, code byte) model.Result {
	r := model.Result{Release: model.Release{Version: version, Published: day0.AddDate(0, 0, i*9), Prerelease: strings.Contains(version, "-")}}
	at := model.Attempt{Runtime: "node22", Stage: "run", Duration: 412 * time.Millisecond}
	switch code {
	case 'X':
		r.Verdict, r.Reason = model.Affected, "prototype was polluted"
		at.Output = "merging {\"__proto__\": {\"polluted\": true}}\nwhichver: affected prototype was polluted\n"
	case '.':
		r.Verdict, r.Reason = model.Unaffected, "keys were filtered"
		at.Output = "merging {\"__proto__\": {\"polluted\": true}}\nwhichver: unaffected keys were filtered\n"
	case '-':
		r.Verdict, r.Reason = model.Absent, "merge is not exported"
		at.Output = "whichver: absent merge is not exported\n"
	case 'x', ':':
		r.Verdict, r.Inferred = model.Skipped, model.Affected
		if code == ':' {
			r.Inferred = model.Unaffected
		}
		return r
	default:
		r.Verdict, r.Reason = model.Unknown, "npm install failed: no matching version of node-gyp"
		at.Stage, at.ExitCode = "install", 1
		at.Output = "npm error code ETARGET\nnpm error notarget No matching version found for node-gyp@^0.6.1.\n"
		if code == 'T' {
			r.Reason = "the script was still running at the time limit"
			at.Stage, at.TimedOut, at.ExitCode, at.Output, at.Duration = "run", true, 137, "", time.Minute
		}
		if code == 'C' {
			r.Reason = "the script crashed before it said anything: TypeError in " + version
			at.Stage, at.Output = "run", "TypeError: Cannot read properties of undefined (reading 'merge')\n    at /work/repro/repro.js:4:14\n"
		}
	}
	at.Verdict, at.Reason = r.Verdict, r.Reason
	r.Runtime = "node22"
	r.Attempts = []model.Attempt{at}
	if r.Verdict == model.Unknown {
		at.Runtime = "node8"
		r.Attempts = append(r.Attempts, at)
	}
	return r
}

// build makes a report from "line codes" pairs: "1.2 ...XX." is 1.2.0 to 1.2.5.
func build(eco, pkg string, lines ...string) *model.Report {
	r := &model.Report{
		Schema: 1, Tool: "whichver 0.1.0", Ecosystem: eco, Package: pkg,
		Started: time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC), Elapsed: 3*time.Minute + 42*time.Second,
		Reproducer: "repro.js", ReproSHA256: strings.Repeat("9f3c", 16), Mode: "all", Deps: "release-date",
		ReproSource: "// whichver: package = " + eco + ":" + pkg + "\nconst { merge } = require('" + pkg + "');\n\nif (!merge) {\n  console.log('whichver: absent merge is not exported');\n  process.exit();\n}\nconst target = {};\nmerge(target, JSON.parse('{\"__proto__\": {\"polluted\": true}}'));\nconsole.log({}.polluted ? 'whichver: affected prototype was polluted' : 'whichver: unaffected keys were filtered');\n",
	}
	i := 0
	for _, l := range lines {
		name, codes, _ := strings.Cut(l, " ")
		for p := range codes {
			r.Results = append(r.Results, rel(i, fmt.Sprintf("%s.%d", name, p), codes[p]))
			i++
		}
	}
	r.Intervals = ranges.Compute(r.Results)
	return r
}

func simple() *model.Report {
	r := build("npm", "deep-merge", "1.0 --.", "1.1 ..XX", "1.2 XXXXX", "1.3 X..", "2.0 ....")
	r.Comparison = &model.Comparison{ID: "GHSA-7x4f-2q3p-9w8m", URL: "https://github.com/advisories/GHSA-7x4f-2q3p-9w8m",
		Summary: "Prototype pollution in deep-merge", Ranges: []string{">= 1.1.2, < 1.3.1"}, Agreed: 19}
	return r
}

func backports() *model.Report {
	r := build("npm", "@acme/config-loader",
		"1.8 .....", "1.9 ..XXXXX..", "2.0 XXXX?XXX", "2.1 XXXXXXXXXXXX...", "2.2 XX?XXXXX", "3.0 XXXXXXXXX?.....", "3.1 XXXX", "4.0 XXXXXX....", "4.1 ....")
	r.Comparison = &model.Comparison{ID: "GHSA-3h2x-6c9v-r5jq", Aliases: []string{"CVE-2026-41234"}, URL: "https://github.com/advisories/GHSA-3h2x-6c9v-r5jq",
		Summary: "Config files can overwrite built-in object properties", Ranges: []string{">= 2.0.0, < 2.1.12", ">= 3.0.0, < 3.0.10", ">= 4.0.0, < 4.1.0"}}
	in := func(v string) bool {
		return strings.HasPrefix(v, "2.0.") || strings.HasPrefix(v, "2.1.") || strings.HasPrefix(v, "3.0.") || strings.HasPrefix(v, "4.0.")
	}
	for _, x := range r.Results {
		fixedEarly := (strings.HasPrefix(x.Version, "2.1.") || strings.HasPrefix(x.Version, "3.0.")) && x.Verdict == model.Unaffected
		switch claimed := in(x.Version) && !fixedEarly; {
		case x.Verdict == model.Unknown:
			r.Comparison.Unverified = append(r.Comparison.Unverified, x.Version)
		case x.Verdict == model.Affected && !claimed:
			r.Comparison.Missed = append(r.Comparison.Missed, x.Version)
		case x.Verdict != model.Affected && claimed:
			r.Comparison.Overclaimed = append(r.Comparison.Overclaimed, x.Version)
		default:
			r.Comparison.Agreed++
		}
	}
	return r
}

func huge() *model.Report {
	var lines []string
	for major := 1; major <= 6; major++ {
		for minor := 0; minor < 10; minor++ {
			codes := []byte("..........")
			n := (major-1)*10 + minor
			for p := range codes {
				switch {
				case n < 5:
					codes[p] = '-'
				case n >= 14 && n < 44:
					codes[p] = 'x'
					if p == 0 || p == 9 {
						codes[p] = 'X'
					}
					if n%10 == 9 && p > 6 {
						codes[p] = '.'
					}
				case p%4 != 0:
					codes[p] = ':'
				}
				if n%13 == 3 && p == 5 {
					codes[p] = 'T'
				}
			}
			lines = append(lines, fmt.Sprintf("%d.%d %s", major, minor, codes))
		}
	}
	r := build("npm", "left-to-right", lines...)
	r.Mode = "fast"
	return r
}

func unknowns() *model.Report {
	return build("npm", "native-thing", "0.1 ????????????", "0.2 ??????CCCC", "0.3 CC?TT.", "1.0 X?T.TT")
}

func allSafe() *model.Report { return build("npm", "tidy", "1.0 ......", "1.1 ....", "2.0 .") }

func empty() *model.Report { return build("npm", "ghost") }

const evil = "\x1b[31mred\x1b[0m \x1b]8;;http://evil.example\x07link\x1b]8;;\x07 \u009b2J \u202egnp.exe\u202c \u200b@octocat fixes #1 </script><script>window.pwned=1</script>" +
	"<img src=x onerror=window.pwned=1> | cell `tick` ```\n```\n# heading\r\n[a](javascript:window.pwned=1) \x00\x07\x08 \xff\xfe {{.}} ${1} <!-- "

func hostile() *model.Report {
	r := build("npm", "bad", "1.0 .X", "1.1 X?")
	r.Package, r.Tool, r.Reproducer = "bad"+evil, "tool"+evil, evil
	r.ReproSource = evil + strings.Repeat("`", 9) + "\n</pre></details>"
	r.ReproSHA256, r.Rules = evil, []string{"stdout~" + evil}
	r.Results = append(r.Results, rel(5, "9.9.9"+evil, 'X'))
	for i := range r.Results {
		x := &r.Results[i]
		x.Reason, x.Runtime = evil, evil
		for j := range x.Attempts {
			a := &x.Attempts[j]
			a.Reason, a.Runtime, a.Stage = evil, evil, evil
			a.Output = evil + strings.Repeat("A", 50000) + "\n" + evil
		}
	}
	r.Intervals = ranges.Compute(r.Results)
	r.Comparison = &model.Comparison{ID: evil, Summary: evil, URL: "javascript:window.pwned=1", Ranges: []string{evil},
		Missed: []string{evil}, Overclaimed: []string{evil}, Unverified: []string{evil}}
	return r
}

var fixtures = []struct {
	name string
	make func() *model.Report
}{
	{"simple", simple}, {"backports", backports}, {"huge", huge}, {"unknowns", unknowns},
	{"allsafe", allSafe}, {"empty", empty}, {"hostile", hostile},
}
