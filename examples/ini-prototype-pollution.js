// A section named __proto__ changes Object.prototype (CVE-2020-7788).
// whichver: package = npm:ini
// whichver: advisory = GHSA-qqgx-2p2h-9c37

var ini = require('ini');
var parse = ini.parse || ini.decode;

if (parse('[s]\na = b').s.a !== 'b') {
  console.log('whichver: absent no sections');
  process.exit();
}
['[__proto__]', '[__proto__.x]', '[constructor.prototype]', '[x.__proto__]'].forEach(function (section) {
  try { parse('[x]\ny = z\n' + section + '\npolluted = yes'); } catch (e) {}
  if (({}).polluted || ({}).x) {
    console.log('whichver: affected ' + section + ' reaches Object.prototype');
    process.exit();
  }
});
console.log('whichver: unaffected');
