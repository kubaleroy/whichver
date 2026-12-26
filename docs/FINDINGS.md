# What whichver found in published advisories

On 26 December 2026 whichver checked 36 published advisories, all for bugs that were fixed long ago or are public. It ran 2599 releases. The scripts are in [examples](../examples), so you can repeat any of it with `whichver check examples/NAME`.

In 19 of the 36, whichver and the advisory agree on every release that gave a verdict.

## Affected releases that the advisory does not list

For each of these, the script showed the bug, and the source code of the release explains it. None of this has been reported to anyone yet.

**xml2js 0.6.0** ([GHSA-776f-qx25-q3cc](https://github.com/advisories/GHSA-776f-qx25-q3cc) says `< 0.5.0`). The fix in 0.5.0 made every object without a prototype. 0.6.0 went back to plain objects and checked key names instead, but not the name of the root element. So a document whose root is `<__proto__>` sets the prototype of the result again. 0.6.1 fixes it.

**glob-parent 3.1.0** ([GHSA-ww39-953v-wcq6](https://github.com/advisories/GHSA-ww39-953v-wcq6) says `>= 4.0.0, < 5.1.2`). It has the same regular expression as 4.0.0, and is just as slow: 2,000 braces take about 2 seconds.

**flat 1.6.2** ([GHSA-2j2x-2gpw-g8fm](https://github.com/advisories/GHSA-2j2x-2gpw-g8fm) lists it as the fix for 1.x). The backport blocks `__proto__` but not `constructor.prototype`, which still reaches every object. The fixed 2.x to 5.x releases stop at the function in between.

**semver 1.0.0 to 1.1.4** ([GHSA-c2qf-rxjj-qqgw](https://github.com/advisories/GHSA-c2qf-rxjj-qqgw) starts at 2.0.0-alpha). `validRange` in 1.0.0 needs more than 3 seconds for 64,000 spaces. The slow code is older and not the same as in 2.x, so this may be a matter of definition.

Two more were already covered by a second advisory, which is how it should be: path-to-regexp 0.1.10 and 0.1.11 (GHSA-rhx6-c78j-4q9w), and idna 3.7 to 3.13 (GHSA-65pc-fj4g-8rjx).

## Listed releases that have the fix

**diff 5.2.1 and 4.0.3** ([GHSA-73rr-hh4g-fpgx](https://github.com/advisories/GHSA-73rr-hh4g-fpgx)). Their code is the same as in the fixed 5.2.2 and 4.0.4. Only `package.json` differs, and a minified copy that was missing.

**lodash 4.17.17 and 4.17.18** ([GHSA-p6mc-m468-83gw](https://github.com/advisories/GHSA-p6mc-m468-83gw) names 4.17.19). The main file differs from 4.17.19 only in its version number.

**micromatch 4.0.6** ([GHSA-952p-6rrq-rcjv](https://github.com/advisories/GHSA-952p-6rrq-rcjv) names 4.0.8). It has the fix, 4.0.7 took it out, and 4.0.8 put it back.

Many advisories also list everything from the first release on, long before the vulnerable function existed, as with `defaultsDeep` in lodash before 3.10.0. That does little harm.

## All results

"Not listed" are releases that showed the bug and are missing from the advisory. "Not reproduced" are listed releases where the script did not show the bug; that can also mean the script misses a form of it.

| Advisory | Package and script | Releases | Affected | Not listed | Not reproduced | Unknown |
|---|---|---|---|---|---|---|
| [GHSA-93q8-gq69-wqmw](https://github.com/advisories/GHSA-93q8-gq69-wqmw) | [npm:ansi-regex](../examples/ansi-regex-redos.js) | 24 | 5 | – | – | – |
| [GHSA-v6h2-p8h4-qcjw](https://github.com/advisories/GHSA-v6h2-p8h4-qcjw) | [npm:brace-expansion](../examples/brace-expansion-redos.js) | 71 | 18 | – | – | – |
| [GHSA-f886-m6hf-6m8v](https://github.com/advisories/GHSA-f886-m6hf-6m8v) | [npm:brace-expansion](../examples/brace-expansion-zero-step.js) | 71 | 26 | – | – | – |
| [GHSA-pxg6-pf52-xh8x](https://github.com/advisories/GHSA-pxg6-pf52-xh8x) | [npm:cookie](../examples/cookie-serialize-injection.js) | 36 | 25 | – | – | – |
| [GHSA-73rr-hh4g-fpgx](https://github.com/advisories/GHSA-73rr-hh4g-fpgx) | [npm:diff](../examples/diff-parsepatch-loop.js) | 56 | 22 | – | 1.0.0 to 5.2.1 (26) | – |
| [GHSA-ff7x-qrg7-qggm](https://github.com/advisories/GHSA-ff7x-qrg7-qggm) | [npm:dot-prop](../examples/dot-prop-prototype-pollution.js) | 32 | 13 | – | 1.0.0, 1.0.1 | – |
| [GHSA-2j2x-2gpw-g8fm](https://github.com/advisories/GHSA-2j2x-2gpw-g8fm) | [npm:flat](../examples/flat-prototype-pollution.js) | 28 | 21 | 1.6.2 | – | – |
| [GHSA-2c4m-59x9-fr2g](https://github.com/advisories/GHSA-2c4m-59x9-fr2g) | [go:github.com/gin-gonic/gin](../examples/gin-attachment-filename.go) | 29 | 17 | – | – | 1 |
| [GHSA-ww39-953v-wcq6](https://github.com/advisories/GHSA-ww39-953v-wcq6) | [npm:glob-parent](../examples/glob-parent-redos.js) | 17 | 5 | 3.1.0 | – | – |
| [GHSA-jjg7-2v4v-x38h](https://github.com/advisories/GHSA-jjg7-2v4v-x38h) | [pypi:idna](../examples/idna-encode-quadratic.py) | 44 | 34 | 3.7 to 3.13 (7) | – | 1 |
| [GHSA-qqgx-2p2h-9c37](https://github.com/advisories/GHSA-qqgx-2p2h-9c37) | [npm:ini](../examples/ini-prototype-pollution.js) | 29 | 15 | – | – | – |
| [GHSA-462w-v97r-4m45](https://github.com/advisories/GHSA-462w-v97r-4m45) | [pypi:jinja2](../examples/jinja2-sandbox-format-map.py) | 48 | 25 | – | – | 5 |
| [GHSA-jphg-qwrw-7w9g](https://github.com/advisories/GHSA-jphg-qwrw-7w9g) | [gem:json](../examples/json-nil-options-object-creation.rb) | 140 | 36 | – | 0.4.0, 0.4.1, 0.4.2 | 28 |
| [GHSA-9c47-m6qq-7p4h](https://github.com/advisories/GHSA-9c47-m6qq-7p4h) | [npm:json5](../examples/json5-prototype-pollution.js) | 20 | 17 | – | – | – |
| [GHSA-jf85-cpcp-j695](https://github.com/advisories/GHSA-jf85-cpcp-j695) | [npm:lodash](../examples/lodash-defaultsdeep-prototype-pollution.js) | 113 | 45 | – | 0.1.0 to 3.9.3 (55) | – |
| [GHSA-p6mc-m468-83gw](https://github.com/advisories/GHSA-p6mc-m468-83gw) | [npm:lodash](../examples/lodash-set-prototype-pollution.js) | 113 | 56 | – | 4.17.17, 4.17.18 | – |
| [GHSA-35jh-r3h4-6jhm](https://github.com/advisories/GHSA-35jh-r3h4-6jhm) | [npm:lodash](../examples/lodash-template-variable-injection.js) | 113 | 108 | – | 0.4.0 | – |
| [GHSA-29mw-wpgm-hmr9](https://github.com/advisories/GHSA-29mw-wpgm-hmr9) | [npm:lodash](../examples/lodash-trim-redos.js) | 113 | 52 | – | – | – |
| [GHSA-952p-6rrq-rcjv](https://github.com/advisories/GHSA-952p-6rrq-rcjv) | [npm:micromatch](../examples/micromatch-braces-redos.js) | 69 | 24 | – | 0.1.0 to 4.0.6 (44) | – |
| [GHSA-3ppc-4f35-3m26](https://github.com/advisories/GHSA-3ppc-4f35-3m26) | [npm:minimatch](../examples/minimatch-stars-redos.js) | 173 | 117 | – | – | – |
| [GHSA-9wv6-86v2-598j](https://github.com/advisories/GHSA-9wv6-86v2-598j) | [npm:path-to-regexp](../examples/path-to-regexp-redos.js) | 75 | 61 | 0.1.10, 0.1.11 | – | – |
| [GHSA-3v7f-55p6-f55p](https://github.com/advisories/GHSA-3v7f-55p6-f55p) | [npm:picomatch](../examples/picomatch-posix-class-injection.js) | 35 | 27 | – | – | 2 |
| [GHSA-4cpg-3vgw-4877](https://github.com/advisories/GHSA-4cpg-3vgw-4877) | [npm:plist](../examples/plist-prototype-pollution.js) | 40 | 22 | – | – | 1 |
| [GHSA-ffqj-6fqr-9h24](https://github.com/advisories/GHSA-ffqj-6fqr-9h24) | [pypi:pyjwt](../examples/pyjwt-key-confusion.py) | 56 | 14 | – | – | 2 |
| [GHSA-8q59-q68h-6hv4](https://github.com/advisories/GHSA-8q59-q68h-6hv4) | [pypi:pyyaml](../examples/pyyaml-full-load.py) | 18 | 10 | – | – | – |
| [GHSA-hrpp-h998-j3pp](https://github.com/advisories/GHSA-hrpp-h998-j3pp) | [npm:qs](../examples/qs-proto-array-hang.js) | 174 | 45 | – | 0.0.1 to 3.1.0 (53) | – |
| [GHSA-m5pq-gvj9-9vr8](https://github.com/advisories/GHSA-m5pq-gvj9-9vr8) | [cargo:regex](../examples/regex-empty-repetition.rs) | 79 | 41 | – | – | – |
| [GHSA-c2qf-rxjj-qqgw](https://github.com/advisories/GHSA-c2qf-rxjj-qqgw) | [npm:semver](../examples/semver-range-redos.js) | 120 | 97 | 1.0.0 to 1.1.4 (20) | – | – |
| [GHSA-4jqc-8m5r-9rpr](https://github.com/advisories/GHSA-4jqc-8m5r-9rpr) | [npm:set-value](../examples/set-value-array-path.js) | 25 | 14 | – | 0.1.0 to 0.2.0 (7) | – |
| [GHSA-4g88-fppr-53pp](https://github.com/advisories/GHSA-4g88-fppr-53pp) | [npm:set-value](../examples/set-value-prototype-pollution.js) | 25 | 18 | – | – | – |
| [GHSA-2m57-hf25-phgg](https://github.com/advisories/GHSA-2m57-hf25-phgg) | [pypi:sqlparse](../examples/sqlparse-nested-lists.py) | 40 | 32 | – | – | – |
| [GHSA-72xf-g2v4-qvf3](https://github.com/advisories/GHSA-72xf-g2v4-qvf3) | [npm:tough-cookie](../examples/tough-cookie-prototype-pollution.js) | 52 | 37 | – | – | 4 |
| [GHSA-5mv2-rx3q-4w2v](https://github.com/advisories/GHSA-5mv2-rx3q-4w2v) | [composer:twig/twig](../examples/twig-sort-callable.php) | 250 | 36 | – | v2.0.0 to v2.11.3 (32) | 1 |
| [GHSA-6fc8-4gx4-v693](https://github.com/advisories/GHSA-6fc8-4gx4-v693) | [npm:ws](../examples/ws-protocol-header-redos.js) | 198 | 32 | – | – | 26 |
| [GHSA-776f-qx25-q3cc](https://github.com/advisories/GHSA-776f-qx25-q3cc) | [npm:xml2js](../examples/xml2js-prototype-pollution.js) | 51 | 42 | 0.6.0 | – | 6 |
| [GHSA-c4w7-xm78-47vh](https://github.com/advisories/GHSA-c4w7-xm78-47vh) | [npm:y18n](../examples/y18n-prototype-pollution.js) | 22 | 12 | – | 1.0.0 | – |

`--mode fast` would have run 1590 of these 2599 releases. Of those it left out, it would have been wrong about one.
