// Quadratic time in brace-expansion on commas after a closed brace
// (CVE-2025-5889).
// whichver: package = npm:brace-expansion
// whichver: advisory = GHSA-v6h2-p8h4-qcjw
// whichver: timeout = 60s

var lib = require('brace-expansion');
var expand = lib.expand || lib.default || lib;

for (var n = 5000; n <= 160000; n *= 2) {
  var t = Date.now();
  expand('{a}' + Array(n).join(',') + '\n');
  t = Date.now() - t;
  if (t > 1000) {
    console.log('whichver: affected ' + n + ' commas take ' + t + ' ms');
    process.exit();
  }
}
console.log('whichver: unaffected');
