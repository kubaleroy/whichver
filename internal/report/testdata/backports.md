### Affected versions of `npm:@acme/config-loader`

| Affected | First fixed release |
| --- | --- |
| `>= 1.9.2, < 1.9.7` | `1.9.7` |
| `>= 2.0.0, < 2.1.12` | `2.1.12` |
| `>= 2.2.0, < 3.0.10` | `3.0.10` |
| `>= 3.1.0, < 4.0.6` | `4.0.6` |

- `>= 2.0.0, < 2.1.12`: Inside this range, 1 release could not be determined (2.0.4).
- `>= 2.2.0, < 3.0.10`: Inside this range, 1 release could not be determined (2.2.2).
- `>= 2.2.0, < 3.0.10`: The fix may be older than 3.0.10: 1 release could not be determined (3.0.9).

Of 78 releases, 50 are affected, 25 are not and 3 could not be determined.

### Compared with [GHSA-3h2x-6c9v-r5jq](https://github.com/advisories/GHSA-3h2x-6c9v-r5jq)

**The advisory misses 16 affected releases:** `1.9.2 to 1.9.6 (5 releases)`, `2.2.0`, `2.2.1`, `2.2.3 to 2.2.7 (5 releases)`, `3.1.0 to 3.1.3 (4 releases)`

The advisory also lists 4 releases where this script did not reproduce the bug. Either the advisory is too wide, or the script misses a form of the bug: `4.0.6 to 4.0.9 (4 releases)`

3 releases could not be checked against the advisory: `2.0.4`, `2.2.2`, `3.0.9`

The advisory says: `>= 2.0.0, < 2.1.12 || >= 3.0.0, < 3.0.10 || >= 4.0.0, < 4.1.0`

### Every release

```text
1.8  .....             not affected
1.9  ..XXXXX..         affected from 1.9.2, fixed in 1.9.7
2.0  XXXX?XXX          affected, 1 unknown
2.1  XXXXXXXXXXXX...   fixed in 2.1.12
2.2  XX?XXXXX          affected, 1 unknown
3.0  XXXXXXXXX?.....   fixed in 3.0.10, 1 unknown
3.1  XXXX              affected
4.0  XXXXXX....        fixed in 4.0.6
4.1  ....              not affected
```

`X` affected; `.` not affected; `?` unknown.

### Could not be determined: 3 releases

- 3 releases: `npm install failed: no matching version of node-gyp`. `2.0.4`, `2.2.2`, `3.0.9`

<details>
<summary>Reproducer</summary>

`repro.js`

```
// whichver: package = npm:@acme/config-loader
const { merge } = require('@acme/config-loader');

if (!merge) {
  console.log('whichver: absent merge is not exported');
  process.exit();
}
const target = {};
merge(target, JSON.parse('{"__proto__": {"polluted": true}}'));
console.log({}.polluted ? 'whichver: affected prototype was polluted' : 'whichver: unaffected keys were filtered');
```
</details>

Made by `whichver 0.1.0` on 2026-12-20 in 3m42s. Each release ran with the dependencies that were current when it was published.
