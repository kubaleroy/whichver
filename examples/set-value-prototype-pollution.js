// set-value follows __proto__ and constructor.prototype in a path written as a
// string (CVE-2019-10747).
// whichver: package = npm:set-value
// whichver: advisory = GHSA-4g88-fppr-53pp

var set = require('set-value');

var o = {};
set(o, 'a.b', 'c');
if (!o.a || o.a.b !== 'c') throw new Error('it does not set a path');

['__proto__.polluted', 'constructor.prototype.polluted'].forEach(function (path) {
  try { set({}, path, 'yes'); } catch (e) {}
  if (({}).polluted) {
    console.log('whichver: affected ' + path + ' reaches Object.prototype');
    process.exit();
  }
});
console.log('whichver: unaffected');
