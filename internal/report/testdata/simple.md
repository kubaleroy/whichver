### Affected versions of `npm:deep-merge`

| Affected | First fixed release |
| --- | --- |
| `>= 1.1.2, < 1.3.1` | `1.3.1` |


Of 19 releases, 8 are affected and 11 are not (in 2 of them the feature does not exist).

### Compared with [GHSA-7x4f-2q3p-9w8m](https://github.com/advisories/GHSA-7x4f-2q3p-9w8m)

The advisory is right about every release.

The advisory says: `>= 1.1.2, < 1.3.1`

### Every release

```text
1.0  --.     not affected
1.1  ..XX    affected from 1.1.2
1.2  XXXXX   affected
1.3  X..     fixed in 1.3.1
2.0  ....    not affected
```

`X` affected; `.` not affected; `-` feature absent.

<details>
<summary>Reproducer</summary>

`repro.js`

```
// whichver: package = npm:deep-merge
const { merge } = require('deep-merge');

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
