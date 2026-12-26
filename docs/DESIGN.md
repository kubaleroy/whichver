# Whichver: design

**Goal.** Given a script that reproduces a bug, say which published releases of a package have it, and prove it by running every one.

**Why.** Affected-version ranges in advisories are mostly written by hand. Too narrow, and users of a vulnerable release are never warned. Too wide, and everybody gets false alarms. Bisecting tools assume one good-to-bad change, which fixes backported to older branches break.

**For.** Open-source maintainers writing an advisory, security people checking one, anyone asking "since when?" about a bug.

**Non-goals.** Finding vulnerabilities, writing exploits, scanning projects, hosting a service.

## Principles

1. **Three-way honesty.** A script that crashes on an old release proves nothing. Every release ends as affected, unaffected, absent (feature does not exist yet) or unknown. Unknown is always shown, never folded into a range silently.
2. **Package code never runs with network access.** Download steps run only the image's own tools, with install scripts off. Build and run steps have no network. The sandbox refuses anything else.
3. **Period-correct.** Dependencies are resolved as of the release date, and a ladder of runtimes is tried, so that old releases actually run.
4. **Nothing to learn first.** One reproducer file; settings can live in comments at its top.

## The reproducer contract

The script says what it saw by printing one line on stdout:

    whichver: affected [reason]
    whichver: unaffected [reason]
    whichver: absent [reason]

Or rules decide: `affected-if`, `unaffected-if`, `absent-if`, each with a condition:
`exit=N`, `exit!=N`, `timeout`, `oom`, `stdout~REGEX`, `stderr~REGEX`, `output~REGEX`.
Two different answers, or none, mean unknown.

Settings in comments: `// whichver: package = npm:lodash` (or `#`), keys as the long flags.

## Parts

| Package | Job |
|---|---|
| model | shared types |
| version | ordering per ecosystem |
| ecosystem | list releases, plan installs |
| sandbox | docker/podman runner |
| engine | reproducer parsing, scheduling, verdicts, cache, fast mode |
| ranges | results -> intervals -> npm/GHSA/OSV range text |
| advisory | fetch OSV record, compare with results |
| report | terminal, JSON, HTML, Markdown, OSV output |
| cmd/whichver | command line |

No third-party Go modules.
