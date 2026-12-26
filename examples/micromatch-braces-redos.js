// Quadratic time in micromatch.braces on many open braces (CVE-2024-4067).
// whichver: package = npm:micromatch
// whichver: advisory = GHSA-952p-6rrq-rcjv
// whichver: timeout = 60s

// The braces package below it is slow on this input too in old releases. That is
// a bug of its own, so a stand-in keeps it out of the measurement.
var Module = require('module');
var load = Module._load;
Module._load = function (name) {
  if (name === 'braces') return function (pattern) { return [pattern]; };
  return load.apply(this, arguments);
};

var micromatch = require('micromatch');

if (!micromatch.braces) {
  console.log('whichver: absent no braces function');
  process.exit();
}
for (var n = 5000; n <= 160000; n *= 2) {
  var t = Date.now();
  micromatch.braces(Array(n).join('{'));
  t = Date.now() - t;
  if (t > 1000) {
    console.log('whichver: affected ' + n + ' braces take ' + t + ' ms');
    process.exit();
  }
}
console.log('whichver: unaffected');
