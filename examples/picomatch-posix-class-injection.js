// The class name in [[:constructor:]] is looked up on a plain object, so names
// from Object.prototype end up in the expression as source code
// (CVE-2026-33672).
// whichver: package = npm:picomatch
// whichver: advisory = GHSA-3v7f-55p6-f55p

var picomatch = require('picomatch');

if (!/a-zA-Z/.test(picomatch.makeRe('[[:alpha:]]', { posix: true }).source)) {
  console.log('whichver: absent no POSIX classes');
} else {
  var source = picomatch.makeRe('[[:constructor:]]', { posix: true }).source;
  console.log(/native code/.test(source) ? 'whichver: affected ' + source : 'whichver: unaffected');
}
