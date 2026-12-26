### Affected versions of `npm:tidy`

**No release is affected, out of 11.**


### Every release

```text
1.0  ......   not affected
1.1  ....     not affected
2.0  .        not affected
```

`.` not affected.

<details>
<summary>Reproducer</summary>

`repro.js`

```
// whichver: package = npm:tidy
const { merge } = require('tidy');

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
