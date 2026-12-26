### Affected versions of `npm:ghost`

**No releases were tested, so there is no answer.**


<details>
<summary>Reproducer</summary>

`repro.js`

```
// whichver: package = npm:ghost
const { merge } = require('ghost');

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
