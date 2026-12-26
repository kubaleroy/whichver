// A sequence with step zero never ends (CVE-2026-33750).
// whichver: package = npm:brace-expansion
// whichver: advisory = GHSA-f886-m6hf-6m8v

var vm = require('vm');
var lib = require('brace-expansion');
var expand = lib.expand || lib.default || lib;

if (String(expand('{1..5..2}')) !== '1,3,5') {
  console.log('whichver: absent no sequences with a step');
  process.exit();
}
// vm stops the loop before it has eaten all memory.
try {
  vm.runInNewContext('expand("{1..2..0}")', { expand: expand }, { timeout: 1000 });
  console.log('whichver: unaffected');
} catch (e) {
  if (!/timed out|Invalid array length/.test(e.message)) throw e;
  console.log('whichver: affected ' + e.message);
}
