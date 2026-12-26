### Affected versions of `npm:native-thing`

| Affected | First fixed release |
| --- | --- |
| `>= 1.0.0, < 1.0.3` | `1.0.3` |

- `>= 1.0.0, < 1.0.3`: `The fix may be older than 1.0.3: 2 releases could not be determined (1.0.1, 1.0.2).`

Of 34 releases, 1 is affected, 2 are not and 31 could not be determined.

### Every release

```text
0.1  ????????????   unknown
0.2  ??????????     unknown
0.3  ?????.         not affected, 5 unknown
1.0  X??.??         fixed in 1.0.3, 4 unknown
```

`X` affected; `.` not affected; `?` unknown.

### Could not be determined: 31 releases

- 20 releases: `npm install failed: no matching version of node-gyp`. `0.1.0 to 0.2.5 (18 releases)`, `0.3.2`, `1.0.1`
- 6 releases: `the script crashed before it said anything: TypeError in <version>`. `0.2.6 to 0.3.1 (6 releases)`
- 5 releases: `the script was still running at the time limit`. `0.3.3`, `0.3.4`, `1.0.2`, `1.0.4`, `1.0.5`

<details>
<summary>Reproducer</summary>

`repro.js`

```
// whichver: package = npm:native-thing
const { merge } = require('native-thing');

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
