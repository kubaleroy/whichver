# whichver

> **Made with AI:** Unfortunately, this project was largely made by an AI, Anthropic's Claude Opus 5.6, and not written by hand by a person. I know some people are strongly against that, and I'm sorry if that includes you. I'd rather be open about it.

**Which published versions of this package have this bug?** Write a small script that shows the bug. Whichver runs it against every release of the package, in a sandbox, and tells you.

```
$ whichver check examples/minimist-prototype-pollution.js

Affected: < 0.2.1             fixed in 0.2.1
          It has been affected since the oldest release tested, 0.0.0.
          >= 1.0.0, < 1.2.3   fixed in 1.2.3

npm:minimist
Of 31 releases, 21 are affected and 10 are not.

Published advisory GHSA-vh95-rmgr-6w4m
  The advisory is right about every release.

Releases, oldest to newest on each line
  0.0  XXXXXXXXXXX   affected
  0.1  X             affected
  0.2  X....         fixed in 0.2.1
  1.0  X             affected
  1.1  XXXX          affected
  1.2  XXX......     fixed in 1.2.3
  Key: X affected; . not affected
```

The first run took 19 seconds. An edited script takes about 4, because installed releases are kept.

`--html` turns the same result into a page where every release can be opened:

![Report for minimatch, with fixes in eight release lines](docs/report.png)

## Why

The affected range in a security advisory is usually worked out by hand. If it is too narrow, people on a vulnerable release are never warned. If it is too wide, everyone gets false alarms.

Bisecting tools find one version where good turned to bad. Real packages fix a bug in 1.2.3 *and* backport it to 0.2.1, so there is more than one answer. Whichver runs every release instead, and when it can not tell, it says so.

## Start

You need Docker or Podman. Download the file for your system from the [releases page](https://github.com/kubaleroy/whichver/releases) and rename it to `whichver` (on Linux and macOS, also run `chmod +x whichver`), or build it with Go 1.24 or newer:

```
go build ./cmd/whichver
./whichver doctor                 # checks the sandbox
./whichver init npm:lodash        # writes poc.js for you to fill in
./whichver run poc.js --html report.html
```

Packages come from npm (`npm:`), PyPI (`pypi:`), RubyGems (`gem:`), crates.io (`cargo:`), Packagist (`composer:`) and Go modules (`go:`).

## The script

It prints one line that says what it saw:

| Line | Meaning |
|---|---|
| `whichver: affected` | the bug is there |
| `whichver: unaffected` | the same call works as it should |
| `whichver: absent` | this release does not have the feature yet |

Text after the word is shown as the reason. **A crash is not a verdict.** An old release that fails to load, or an API that had another name, ends as *unknown*. It does not count as safe or as affected.

Settings can stand in comments at the top, so that one file is all you need to share:

```js
// whichver: package = npm:minimist
// whichver: advisory = GHSA-vh95-rmgr-6w4m
```

They have the names of the flags: `package`, `advisory`, `with`, `versions`, `timeout`, `repeat`, `mode`, `deps`, `pre`, `affected-if`, `unaffected-if`, `absent-if`. Flags on the command line win. A script can not choose container images, limits or output files.

If you can not change the script, use rules:

```
whichver run hang.js -p npm:ws --affected-if timeout --unaffected-if exit=0 --timeout 10s
whichver run test.py -p pypi:jinja2 --affected-if 'stdout~PWNED' --unaffected-if exit=0
```

Conditions are `exit=N`, `exit!=N`, `timeout`, `oom`, `stdout~REGEX`, `stderr~REGEX` and `output~REGEX`. A verdict that rests on a timeout is run twice, because a busy machine can look like a hang.

## Checking an advisory

```
whichver check GHSA-vh95-rmgr-6w4m poc.js
```

This compares the results with the published range (from [OSV](https://osv.dev)). It exits with 1 if the advisory misses a release that is affected, so it can guard a CI job. With `--strict` it also exits with 1 if a listed release did not show the bug.

The two are not equal. One run is enough to prove a release *affected*. A script that finds nothing may only have missed another form of the bug, so look before you call a range too wide. And before you report a missed release, make sure the bug is in the package itself and not in one of its dependencies.

## Output

`--html`, `--markdown` (to paste on GitHub), `--json`, `--osv` (the `affected` part of an OSV record) and `--ghsa` (the values for GitHub's advisory form) each take a file name, or `-` for stdout. `whichver show report.json` converts a saved report, and `--release 1.2.3` shows what one release printed.

| Exit code | Meaning |
|---|---|
| 0 | done |
| 1 | `check`: the advisory misses affected releases |
| 2 | wrong usage |
| 3 | it could not run, or was stopped early |

## Useful flags

| Flag | Effect |
|---|---|
| `--versions ">=4.0, <5"` | test only these |
| `--mode fast` | test both ends of each release line and search between them; releases left out are marked as inferred |
| `--deps latest` | use today's dependencies instead of those from the release date |
| `--with "werkzeug<1"` | install something next to the package |
| `--repeat 20` | for bugs that show only sometimes |
| `--pre` | include pre-releases |
| `--jobs N` | releases at the same time |

## Safety

You are running old, possibly malicious packages, and maybe a stranger's script. Whichver is built on that assumption:

- **Package code never runs with network access.** Download steps run only the package manager, with install scripts off. Building and running happen with no network at all.
- Every container has a read-only system, no capabilities, an unprivileged user, and limits on memory, processes and time. It sees none of your files or environment variables.
- Output is treated as hostile: it can not send escape codes to your terminal or script to the HTML report.

It is still a container, not a virtual machine. A kernel exploit could get out. For something you believe to be actively malicious, run whichver inside a VM.

## How it treats old releases

Old releases break on new tools, and that has nothing to do with the bug. So each release gets the dependencies that existed when it was published, and a runtime from its time: if the first one proves nothing, up to two older ones are tried. How exactly this works depends on the registry, see [docs/ECOSYSTEMS.md](docs/ECOSYSTEMS.md).

## Limits

- Only what a registry still serves can be tested. Unpublished releases can not.
- The answer is as good as the script.
- Whichver is tested on Linux with Docker. Podman works in the basic tests. On macOS and Windows it builds and passes its tests, but it has not been tried there with real containers.
- Bugs that need a browser, a real server on the internet or special hardware do not fit in the sandbox. A server on localhost inside the script does.

[docs/FINDINGS.md](docs/FINDINGS.md) lists what whichver found when it checked real advisories. The scripts are in [examples](examples).

MIT licence.
