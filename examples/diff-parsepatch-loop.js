// parsePatch never returns when a file name in the patch holds a carriage
// return or a Unicode line separator (CVE-2026-24001).
// whichver: package = npm:diff
// whichver: advisory = GHSA-73rr-hh4g-fpgx

var vm = require('vm');
var diff;
try {
  diff = require('diff');
} catch (e) {
  diff = require('diff/dist/diff'); // 2.0.1 and 4.0.0 lack their main file
}

function patch(name) {
  return '--- ' + name + '\n+++ ' + name + '\n@@ -1,1 +1,1 @@\n-a\n+b\n';
}

if (!diff.parsePatch || diff.parsePatch(patch('file'))[0].hunks.length !== 1) {
  console.log('whichver: absent no parsePatch');
  process.exit();
}
// Releases before 3.0 coped with one separator in a name, but not with two.
['\r', '\u2028', '\u2029'].forEach(function (separator) {
  try {
    // vm stops the loop before it has eaten all memory.
    vm.runInNewContext('parse(text)', { parse: diff.parsePatch, text: patch('a' + separator + 'b' + separator + 'c') }, { timeout: 1000 });
  } catch (e) {
    if (!/timed out/.test(e.message)) return; // refusing the patch is fine
    console.log('whichver: affected ' + JSON.stringify(separator) + ' in a file name');
    process.exit();
  }
});
console.log('whichver: unaffected');
