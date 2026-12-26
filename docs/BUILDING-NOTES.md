# Notes for the people building the parts in parallel

- Read docs/DESIGN.md and the contract files (internal/model, version/version.go, sandbox/sandbox.go, ecosystem/ecosystem.go). Do not change the contracts; if one is wrong, say so in your report.
- Write only inside the packages you own. No third-party modules. Go 1.24 language level. gofmt and `go vet` clean.
- Registry data, package output and advisories are untrusted: no panics, no path or argument injection, no terminal escapes passed through, bounded reads.
- Test behaviour with table tests from real-world data. Tests that need Docker or the network are guarded by the env var WHICHVER_E2E=1.
- Commit only your own paths: `git add -- <paths> && git commit -m ... -- <paths>`; on an index.lock error, retry. End commit messages with the two attribution lines used by the first commit (`git log -1`).
- This machine: Docker works. Internet goes through a proxy on 127.0.0.1 (HTTPS_PROXY) with a private CA at /root/.ccr/ca-bundle.crt, so a container step that needs network has to use `--network host`, HTTPS_PROXY and that CA mounted. Never install anything from an unpacked package on the host itself; package code runs only in containers with `--network none`.
