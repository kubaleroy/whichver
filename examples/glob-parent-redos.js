// Cubic time in the expression with which glob-parent looks for an enclosure at
// the end of the pattern (CVE-2020-28469).
// whichver: package = npm:glob-parent
// whichver: advisory = GHSA-ww39-953v-wcq6
// whichver: timeout = 60s

var lib = require('glob-parent');
var parent = typeof lib === 'function' ? lib : lib.default || lib.globParent;

if (parent('a/*.js') !== 'a') throw new Error('it does not work');

// Stops at 4000, where a cubic expression takes seconds. The fixed ones, and
// old releases of is-glob, still take quadratic time; that is another matter.
for (var n = 500; n <= 4000; n *= 2) {
  var t = Date.now();
  parent(Array(n).join('{'));
  t = Date.now() - t;
  if (t > 1000) {
    console.log('whichver: affected ' + n + ' braces take ' + t + ' ms');
    process.exit();
  }
}
console.log('whichver: unaffected');
