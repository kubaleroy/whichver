// Several stars in a row, then a letter the name does not have, take
// exponential time (CVE-2026-26996).
// whichver: package = npm:minimatch
// whichver: advisory = GHSA-3ppc-4f35-3m26
// whichver: timeout = 60s

var lib = require('minimatch');
var minimatch = lib.minimatch || lib.default || lib;

if (!minimatch('aaXa', '*X*') || minimatch('aaa', '*X*')) throw new Error('it does not match as expected');

// The star at the end keeps later releases off a shortcut they take for *X.
// 0.0.x made one group of two stars, so it needs more of them.
[6, 12].forEach(function (stars) {
  for (var length = 10; length <= 90; length += stars === 6 ? 10 : 2) {
    var t = Date.now();
    minimatch(Array(length).join('a'), Array(stars + 1).join('*') + 'X*');
    t = Date.now() - t;
    if (t > 1000) {
      console.log('whichver: affected ' + stars + ' stars on ' + length + ' characters take ' + t + ' ms');
      process.exit();
    }
  }
});
console.log('whichver: unaffected');
