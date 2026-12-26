// Way around the fix of CVE-2019-10747: a path that is an array, with keys that
// are arrays themselves (CVE-2021-23440).
// whichver: package = npm:set-value
// whichver: advisory = GHSA-4jqc-8m5r-9rpr

var set = require('set-value');

var o = {};
try { set(o, ['a', 'b'], 'c'); } catch (e) {}
if (!o.a || o.a.b !== 'c') {
  console.log('whichver: absent paths cannot be arrays');
  process.exit();
}
[
  [['__proto__'], 'polluted'],
  [['constructor'], ['prototype'], 'polluted'],
  ['__proto__', 'polluted'],
  ['constructor', 'prototype', 'polluted']
].forEach(function (path) {
  try { set({}, path, 'yes'); } catch (e) {}
  if (({}).polluted) {
    console.log('whichver: affected ' + JSON.stringify(path) + ' reaches Object.prototype');
    process.exit();
  }
});
console.log('whichver: unaffected');
