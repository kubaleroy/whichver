# How each registry is handled

The steps are the same everywhere. A download step has network and runs only trusted tools. Then a build step without network compiles what needs compiling. Then the script runs, also without network. Whichver refuses any plan in which a download follows a build.

| | Prefix | Dependencies as of the release date | Oldest runtime |
|---|---|---|---|
| npm | `npm:` | `npm install --before` | Node.js images picked by date |
| PyPI | `pypi:` | `uv --exclude-newer`; source-only releases are built | Python 2.7 and 3.6 |
| RubyGems | `gem:` | chosen from registry dates | Ruby 2.1 |
| crates.io | `cargo:` | chosen from registry dates | Rust 1.40 |
| Packagist | `composer:` | chosen from registry dates | PHP 5.6 |
| Go modules | `go:` | chosen from registry dates | Go 1.16 |

If nothing that old satisfies the requirements, newer dependencies are used, because a release that runs tells you more than one that does not. (For Go it is the oldest later tag.)

## Share of releases that give a verdict

Measured on 26 December 2026 with a script that only loads the package and uses it. "Sampled" means spread over all release lines.

| Package | Verdicts | | Package | Verdicts |
|---|---|---|---|---|
| npm minimist | 31 of 31 | | gem rack | 176 of 176 |
| npm lodash | 40 of 40, sampled | | gem json | 112 of 140 |
| npm express | 24 of 25, sampled | | cargo semver | 46 of 64 |
| npm ws | 172 of 198 | | cargo regex | 79 of 79 since 1.0.0 |
| npm bcrypt | 26 of 40, sampled | | composer monolog | 87 of 89 |
| pypi pyyaml | 18 of 18 | | composer twig | 249 of 250 |
| pypi jinja2 | 48 of 48 | | go mux | 14 of 14 |
| pypi markdown2 | 61 of 61 | | go gin | 28 of 29 |
| pypi pillow | 23 of 24, sampled | | | |

## Known gaps

- **npm:** packages built with `node-waf` (before 2012) can not be built. Dependencies from git are refused, because npm runs their scripts even when told not to. So are dependencies given as a web address, because a package could use them to reach your local network.
- **PyPI:** requirements that a `setup.py` computes are missed, since it is read and not run while there is network.
- **RubyGems:** yanked gems are not listed by the registry. Code for Ruby 1.8 does not run.
- **crates.io:** releases from before Rust 1.0 do not compile.
- **Go:** each installed release takes about 80 MB, so the 4 GB cache holds about 50. Modules without tags show only their newest commit.
- **Rust and Go scripts** do not compile when a function is missing. Use an `absent-if` rule such as `absent-if = stderr~undefined: pkg.Name`.
- **Compiled packages** need the full container images, about 1 GB each.
