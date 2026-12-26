// dotProp.set follows __proto__, constructor and prototype (CVE-2020-8116).
// whichver: package = npm:dot-prop
// whichver: advisory = GHSA-ff7x-qrg7-qggm

var dotProp = require('dot-prop');
var set = dotProp.set || dotProp.setProperty || (dotProp.default && dotProp.default.set);

if (!set) {
  console.log('whichver: absent no set');
  process.exit();
}
['__proto__.polluted', 'constructor.prototype.polluted'].forEach(function (path) {
  try { set({}, path, 'yes'); } catch (e) {}
  if (({}).polluted) {
    console.log('whichver: affected ' + path + ' reaches Object.prototype');
    process.exit();
  }
});
console.log('whichver: unaffected');
