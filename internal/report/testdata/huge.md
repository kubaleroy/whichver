### Affected versions of `npm:left-to-right`

| Affected | First fixed release |
| --- | --- |
| `>= 2.4.0, < 2.9.7` | `2.9.7` |
| `>= 3.0.0, < 3.9.7` | `3.9.7` |
| `>= 4.0.0, < 4.9.7` | `4.9.7` |
| `>= 5.0.0, < 5.4.0` | `5.4.0` |

- `>= 2.4.0, < 2.9.7`: `Inside this range, 1 release could not be determined (2.6.5).`
- `>= 3.0.0, < 3.9.7`: `Inside this range, 1 release could not be determined (3.9.5).`
- `>= 5.0.0, < 5.4.0`: `Inside this range, 1 release could not be determined (5.2.5).`

Of 600 releases, 288 are affected, 307 are not (in 49 of them the feature does not exist) and 5 could not be determined.

Fast mode: 405 releases were not run. Their verdict is taken from the releases around them.

### Every release

```text
1.0 to 1.2  ------------------------------                          not affected
1.3         -----?----                                              not affected, 1 unknown
1.4         ----------                                              not affected
1.5 to 2.3  .:::.:::.:.:::.:::.:.:::.:::.:.:::.:::.:.:::.:::.:.::   not affected
            :.:::.:.:::.:::.:.:::.:::.:.:::.:::.:
2.4 to 2.5  XxxxxxxxxXXxxxxxxxxX                                    affected
2.6         Xxxxx?xxxX                                              affected, 1 unknown
2.7 to 2.8  XxxxxxxxxXXxxxxxxxxX                                    affected
2.9         Xxxxxxx...                                              fixed in 2.9.7
3.0 to 3.8  XxxxxxxxxXXxxxxxxxxXXxxxxxxxxXXxxxxxxxxXXxxxxxxxxXXxx   affected
            xxxxxxXXxxxxxxxxXXxxxxxxxxXXxxxxxxxxX
3.9         Xxxxx?x...                                              fixed in 3.9.7, 1 unknown
4.0 to 4.8  XxxxxxxxxXXxxxxxxxxXXxxxxxxxxXXxxxxxxxxXXxxxxxxxxXXxx   affected
            xxxxxxXXxxxxxxxxXXxxxxxxxxXXxxxxxxxxX
4.9         Xxxxxxx...                                              fixed in 4.9.7
5.0 to 5.1  XxxxxxxxxXXxxxxxxxxX                                    affected
5.2         Xxxxx?xxxX                                              affected, 1 unknown
5.3         XxxxxxxxxX                                              affected
5.4 to 6.4  .:::.:::.:.:::.:::.:.:::.:::.:.:::.:::.:.:::.:::.:.::   not affected
            :.:::.:.:::.:::.:.:::.:::.:.:::.:::.:.:::.:::.:.:::.:
            ::.:
6.5         .:::.?::.:                                              not affected, 1 unknown
6.6 to 6.9  .:::.:::.:.:::.:::.:.:::.:::.:.:::.:::.:                not affected
```

`X` affected; `x` affected, not run; `.` not affected; `:` not affected, not run; `-` feature absent; `?` unknown.

### Could not be determined: 5 releases

- 5 releases: `the script was still running at the time limit`. `1.3.5`, `2.6.5`, `3.9.5`, `5.2.5`, `6.5.5`

<details>
<summary>Reproducer</summary>

`repro.js`

```
// whichver: package = npm:left-to-right
const { merge } = require('left-to-right');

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
